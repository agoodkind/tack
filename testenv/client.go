package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"

	"github.com/moby/moby/client"
)

func prepareMailpitClient(
	ctx context.Context,
	cli *client.Client,
	holder engine,
	started engine,
	authorityPEM []byte,
) (MailpitFixture, error) {
	password, err := randomHex(ctx, mailpitPasswordBytes)
	if err != nil {
		return MailpitFixture{}, err
	}

	msmtprc := fmt.Appendf(
		nil,
		mailpitMsmtprcFormat,
		holder.address,
		mailpitSMTPPort,
		mailpitSender,
		mailpitUser,
		password,
	)
	directory, err := writeMailpitClientFiles(ctx, holder.name, msmtprc, authorityPEM)
	if err != nil {
		return MailpitFixture{}, err
	}

	fixture := MailpitFixture{
		SMTPHost:    holder.address,
		SMTPPort:    mailpitSMTPPort,
		Msmtprc:     filepath.Join(directory, "msmtprc"),
		CA:          filepath.Join(directory, "ca.pem"),
		TrustBundle: filepath.Join(directory, "trust-bundle.pem"),
		APIBaseURL:  "http://" + net.JoinHostPort(holder.address, mailpitAPIPort),
	}
	if err := waitForMailpit(ctx, fixture); err != nil {
		return MailpitFixture{}, engineStartFailure(ctx, cli, started.name, err)
	}

	slog.InfoContext(
		ctx,
		"testenv.mailpit.ready",
		slog.String("container", started.name),
		slog.String("smtp_host", holder.address),
	)

	return fixture, nil
}

// writeMailpitClientFiles writes the msmtp account file, the CA
// certificate, and the trust bundle, each mode 0600, to a directory of
// their own under the user cache directory, and records the directory for
// [Release].
func writeMailpitClientFiles(
	ctx context.Context,
	containerName string,
	msmtprc []byte,
	caPEM []byte,
) (string, error) {
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		cacheRoot = os.TempDir()
	}

	directory := filepath.Join(cacheRoot, "tack-testenv", containerName)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.mailpit.client_files_failed",
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("create %s: %w", directory, err)
	}

	ownDirectory(directory)

	trustBundle := slices.Concat(systemRoots(), caPEM)
	for name, contents := range map[string][]byte{
		"msmtprc":          msmtprc,
		"ca.pem":           caPEM,
		"trust-bundle.pem": trustBundle,
	} {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			slog.ErrorContext(
				ctx,
				"testenv.mailpit.client_files_failed",
				slog.String("err", err.Error()),
			)

			return "", fmt.Errorf("write %s: %w", path, err)
		}
	}

	return directory, nil
}
