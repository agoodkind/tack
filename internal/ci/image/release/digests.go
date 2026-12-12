package release

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"regexp"

	"goodkind.io/tack/internal/ci/image/environment"
)

const (
	// GitHubSHAEnv is the environment variable key for the release commit SHA.
	GitHubSHAEnv = "GITHUB_SHA"
	// GitHubOutputEnv is the environment variable key for the Actions output
	// file path.
	GitHubOutputEnv = "GITHUB_OUTPUT"
	// GitHubActorEnv is the environment variable key for the registry login
	// username.
	GitHubActorEnv = "GITHUB_ACTOR"
	// GitHubAuthEnv is the environment variable key for the registry
	// authentication credential.
	GitHubAuthEnv = "GITHUB_TOKEN"
	// ServerImageEnv is the environment variable key for the tack-server
	// image repository.
	ServerImageEnv = "TACK_SERVER_IMAGE"
	// AuditConsumerImageEnv is the environment variable key for the
	// tack-audit-consumer image repository.
	AuditConsumerImageEnv = "TACK_AUDIT_CONSUMER_IMAGE"

	outputFilePermBits = 0o666
)

var (
	commitSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	errInvalidCommit = errors.New(
		"GITHUB_SHA must be a 40-character lowercase hexadecimal commit SHA",
	)
)

type digestInputs struct {
	commitSHA          string
	outputPath         string
	actor              string
	token              string
	serverImage        string
	auditConsumerImage string
}

// IsCommitSHA reports whether value is a 40-character lowercase hexadecimal
// Git commit SHA.
//
// A valid SHA contains exactly 40 characters from "0" through "9" or "a"
// through "f".
//
//	if !release.IsCommitSHA(commitSHA) {
//		return errors.New("invalid commit SHA")
//	}
func IsCommitSHA(value string) bool {
	return commitSHAPattern.MatchString(value)
}

// WriteDigests resolves the multi-architecture manifest list digests for
// TACK_SERVER_IMAGE and TACK_AUDIT_CONSUMER_IMAGE at GITHUB_SHA, prints
// both outputs to stdout, and appends them to GITHUB_OUTPUT.
//
// WriteDigests validates GITHUB_SHA and both registry digests before
// writing output. It returns an error without writing GITHUB_OUTPUT if
// validation, registry inspection, or stdout writing fails.
//
// The appended output has this layout:
//
//	server_digest=sha256:<64 lowercase hex characters>
//	consumer_digest=sha256:<64 lowercase hex characters>
func WriteDigests(stdout io.Writer) error {
	inputs, err := readDigestInputs()
	if err != nil {
		return err
	}

	if !IsCommitSHA(inputs.commitSHA) {
		slog.Error(
			"release.commit_sha_rejected",
			slog.String("commit_sha", inputs.commitSHA),
			slog.Any("error", errInvalidCommit),
		)

		return errInvalidCommit
	}

	client := NewClient(nil, inputs.actor, inputs.token)
	ctx := context.Background()

	serverDigest, err := client.ResolveDigest(ctx, inputs.serverImage, inputs.commitSHA)
	if err != nil {
		return err
	}

	consumerDigest, err := client.ResolveDigest(ctx, inputs.auditConsumerImage, inputs.commitSHA)
	if err != nil {
		return err
	}

	content := "server_digest=" + serverDigest + "\nconsumer_digest=" + consumerDigest + "\n"

	_, err = io.WriteString(stdout, content)
	if err != nil {
		return &os.PathError{Op: "write release digests to stdout", Path: "stdout", Err: err}
	}

	return appendOutputFile(inputs.outputPath, content)
}

func readDigestInputs() (digestInputs, error) {
	var inputs digestInputs

	for _, item := range []struct {
		key   string
		value *string
	}{
		{GitHubSHAEnv, &inputs.commitSHA},
		{GitHubOutputEnv, &inputs.outputPath},
		{GitHubActorEnv, &inputs.actor},
		{GitHubAuthEnv, &inputs.token},
		{ServerImageEnv, &inputs.serverImage},
		{AuditConsumerImageEnv, &inputs.auditConsumerImage},
	} {
		value, err := environment.Required(item.key)
		if err != nil {
			return digestInputs{}, &os.PathError{
				Op:   "read release digest input",
				Path: item.key,
				Err:  err,
			}
		}

		*item.value = value
	}

	return inputs, nil
}

func appendOutputFile(path, content string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, outputFilePermBits)
	if err != nil {
		return &os.PathError{Op: "open release digests output file", Path: path, Err: err}
	}

	_, err = file.WriteString(content)
	if err != nil {
		writeErr := &os.PathError{Op: "write release digests output file", Path: path, Err: err}

		closeErr := file.Close()
		if closeErr != nil {
			slog.Error(
				"release.output_file_close_failed",
				slog.String("path", path),
				slog.Any("error", closeErr),
			)
		}

		return writeErr
	}

	err = file.Close()
	if err != nil {
		return &os.PathError{Op: "close release digests output file", Path: path, Err: err}
	}

	return nil
}
