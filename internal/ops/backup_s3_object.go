package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"goodkind.io/tack/internal/telemetry"
)

// putObjectBytes uploads an in-memory body to bucket under key. Used for the
// backup-status success markers, which are a few hundred bytes.
func putObjectBytes(ctx context.Context, client *s3.Client, bucket, key string, body []byte) error {
	logger := telemetry.L(ctx)
	_, err := client.PutObject(
		ctx,
		&s3.PutObjectInput{
			Bucket:        aws.String(bucket),
			Key:           aws.String(key),
			Body:          bytes.NewReader(body),
			ContentLength: aws.Int64(int64(len(body))),
		},
	)
	if err != nil {
		wrapped := fmt.Errorf("put object %s/%s: %w", bucket, key, err)
		logger.ErrorContext(ctx, "backup.s3.put_failed", slog.String("err", wrapped.Error()))

		return wrapped
	}

	logger.InfoContext(
		ctx,
		"backup.s3.put",
		slog.String("bucket", bucket),
		slog.String("key", key),
		slog.Int("bytes", len(body)),
	)

	return nil
}

// listImmediateObjects returns the keys of objects that sit directly under
// prefix, using the delimiter so keys nested in subfolders are excluded, and
// skipping a directory-placeholder object equal to prefix itself. The
// FoundationDB blobstore registers each backup as a zero-byte marker object at
// backups/<name> and keeps the backup's data in its own internal layout.
func listImmediateObjects(
	ctx context.Context,
	client *s3.Client,
	bucket string,
	prefix string,
) ([]string, error) {
	logger := telemetry.L(ctx)
	var out []string

	paginator := s3.NewListObjectsV2Paginator(
		client,
		&s3.ListObjectsV2Input{
			Bucket:    aws.String(bucket),
			Prefix:    aws.String(prefix),
			Delimiter: aws.String("/"),
		},
	)
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			wrapped := fmt.Errorf("list objects %s/%s: %w", bucket, prefix, err)
			logger.ErrorContext(ctx, "backup.s3.list_failed", slog.String("err", wrapped.Error()))

			return nil, wrapped
		}

		for _, obj := range page.Contents {
			if obj.Key != nil && *obj.Key != prefix {
				out = append(out, *obj.Key)
			}
		}
	}

	return out, nil
}

// isObjectNotFound reports whether an S3 error means the key is absent.
// HeadObject returns no typed body, so a NotFound smithy.APIError code or a
// NoSuchKey typed error both indicate absence.
func isObjectNotFound(err error) bool {
	if _, ok := errors.AsType[*s3types.NotFound](err); ok {
		return true
	}

	if _, ok := errors.AsType[*s3types.NoSuchKey](err); ok {
		return true
	}

	if apiErr, ok := errors.AsType[smithy.APIError](err); ok {
		code := apiErr.ErrorCode()

		return code == "NotFound" || code == "NoSuchKey" || code == "404"
	}

	return false
}
