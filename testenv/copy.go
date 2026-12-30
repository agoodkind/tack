package testenv

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"

	"github.com/moby/moby/client"
)

// readContainerFile returns the contents of one regular file in a
// container.
func readContainerFile(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	path string,
) ([]byte, error) {
	copied, err := cli.CopyFromContainer(
		ctx,
		containerName,
		client.CopyFromContainerOptions{SourcePath: path},
	)
	if err != nil {
		slog.DebugContext(ctx, "testenv.copy.unavailable", slog.String("err", err.Error()))

		return nil, fmt.Errorf("%w %s", errCopyFile, path+" from "+containerName+": "+err.Error())
	}

	defer func() { _ = copied.Content.Close() }()
	archive := tar.NewReader(copied.Content)
	header, err := archive.Next()
	if err != nil {
		slog.ErrorContext(ctx, "testenv.copy.read_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("read the archive of %s: %w", path, err)
	}

	if header.Typeflag != tar.TypeReg {
		return nil, fmt.Errorf("%s in %s %w", path, containerName, errIsNotARegularFile)
	}

	contents, err := io.ReadAll(io.LimitReader(archive, maxCopiedFileSize))
	if err != nil {
		slog.ErrorContext(ctx, "testenv.copy.read_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	return contents, nil
}

// fileOwner is the numeric owner of a file and its directory written into
// a container.
type fileOwner struct {
	uid, gid int
}

// openSearchOwner is the opensearch user of the OpenSearch image. The
// engine runs as this user and writes its keystore into the config
// directory.
var openSearchOwner = fileOwner{uid: searchOwnerID, gid: searchOwnerID}

// writeContainerFile writes contents to an absolute path in a container,
// creating the file's directory, with root as the owner. The file is
// readable by every user, because an engine's entrypoint may drop to an
// unprivileged user before reading it.
func writeContainerFile(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	filePath string,
	contents []byte,
) error {
	return writeContainerFileAs(
		ctx,
		cli,
		containerName,
		filePath,
		contents,
		fileOwner{uid: 0, gid: 0},
	)
}

// writeContainerFileAs writes contents like writeContainerFile and sets
// owner on the file and on its directory. The copy replaces the ownership
// of an existing directory at that path.
func writeContainerFileAs(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	filePath string,
	contents []byte,
	owner fileOwner,
) error {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	relative := strings.TrimPrefix(filePath, "/")

	headers := []*tar.Header{
		{
			Typeflag: tar.TypeDir,
			Name:     path.Dir(relative) + "/",
			Mode:     0o755,
			Uid:      owner.uid,
			Gid:      owner.gid,
		},
		{
			Typeflag: tar.TypeReg,
			Name:     relative,
			Mode:     0o644,
			Size:     int64(len(contents)),
			Uid:      owner.uid,
			Gid:      owner.gid,
		},
	}
	for _, header := range headers {
		if err := writer.WriteHeader(header); err != nil {
			slog.ErrorContext(ctx, "testenv.copy.archive_failed", slog.String("err", err.Error()))

			return fmt.Errorf("archive %s: %w", filePath, err)
		}
	}

	if _, err := writer.Write(contents); err != nil {
		slog.ErrorContext(ctx, "testenv.copy.archive_failed", slog.String("err", err.Error()))

		return fmt.Errorf("archive %s: %w", filePath, err)
	}

	if err := writer.Close(); err != nil {
		slog.ErrorContext(ctx, "testenv.copy.archive_failed", slog.String("err", err.Error()))

		return fmt.Errorf("archive %s: %w", filePath, err)
	}

	_, err := cli.CopyToContainer(
		ctx,
		containerName,
		client.CopyToContainerOptions{
			DestinationPath:           "/",
			Content:                   &archive,
			AllowOverwriteDirWithFile: false,
			CopyUIDGID:                true,
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "testenv.copy.write_failed", slog.String("err", err.Error()))

		return fmt.Errorf("copy %s into %s: %w", filePath, containerName, err)
	}

	return nil
}
