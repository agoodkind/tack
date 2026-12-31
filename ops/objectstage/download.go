// Package objectstage writes a downloaded backup artifact to disk without
// letting the download pile up in the page cache. The kernel charges a file's
// cached pages, dirty ones included, to the memory limit of the container that
// wrote them. An artifact staged in one unbroken copy fills the restore
// drill's limit with its own pages, and dirty pages cannot be reclaimed until
// the disk has written them (TACK-516).
package objectstage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"goodkind.io/tack/core/telemetry"
)

// SyncBytes is how much of a download copyToStagedFile writes between
// syncs of the staged file. It bounds the staged data that sits dirty or
// under writeback at once, and on Linux the data that stays cached at all.
const SyncBytes = 8 << 20

// copyToStagedFile copies body into file one SyncBytes chunk at a time,
// syncing the file after every chunk and then releasing the chunk's cached
// pages, and returns the bytes written. The sync makes the chunk's pages clean
// before the next chunk dirties more, and the release returns them to the
// kernel instead of leaving them charged to this process's memory limit.
func copyToStagedFile(ctx context.Context, file *os.File, body io.Reader) (int64, error) {
	var written int64

	for {
		copied, copyErr := io.CopyN(file, body, SyncBytes)
		if copied > 0 {
			if err := file.Sync(); err != nil {
				wrapped := fmt.Errorf(
					"sync %s after %d bytes: %w",
					file.Name(),
					written+copied,
					err,
				)
				slog.ErrorContext(
					ctx,
					"backup.s3.stage_failed",
					slog.String("err", wrapped.Error()),
				)

				return written + copied, wrapped
			}

			releaseCachedPages(ctx, file, written, copied)
			written += copied
		}

		if errors.Is(copyErr, io.EOF) {
			return written, nil
		}

		if copyErr != nil {
			wrapped := fmt.Errorf("copy into %s after %d bytes: %w", file.Name(), written, copyErr)
			slog.ErrorContext(ctx, "backup.s3.stage_failed", slog.String("err", wrapped.Error()))

			return written, wrapped
		}
	}
}

// GetObjectToFile downloads bucket/key to a local file at path, streaming
// the body to disk through [copyToStagedFile], which keeps what the
// download leaves in the page cache bounded whatever the object's size.
//
// Used by the restore drill to stage backup artifacts before loading them
// into a scratch engine.
//
//	"backup.tar"
func GetObjectToFile(ctx context.Context, client *s3.Client, bucket, key, path string) error {
	logger := telemetry.L(ctx)
	out, err := client.GetObject(
		ctx,
		&s3.GetObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		},
	)
	if err != nil {
		wrapped := fmt.Errorf("get object %s/%s: %w", bucket, key, err)
		logger.ErrorContext(ctx, "backup.s3.get_failed", slog.String("err", wrapped.Error()))

		return wrapped
	}
	defer out.Body.Close()

	factory, err := os.Create(path)
	if err != nil {
		wrapped := fmt.Errorf("create %s for download of %s/%s: %w", path, bucket, key, err)
		logger.ErrorContext(ctx, "backup.s3.get_failed", slog.String("err", wrapped.Error()))

		return wrapped
	}
	defer factory.Close()

	written, err := copyToStagedFile(ctx, factory, out.Body)
	if err != nil {
		wrapped := fmt.Errorf("write %s from %s/%s: %w", path, bucket, key, err)
		logger.ErrorContext(ctx, "backup.s3.get_failed", slog.String("err", wrapped.Error()))

		return wrapped
	}

	logger.InfoContext(
		ctx,
		"backup.s3.get",
		slog.String("bucket", bucket),
		slog.String("key", key),
		slog.Int64("bytes", written),
	)

	return nil
}
