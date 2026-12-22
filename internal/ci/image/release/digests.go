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
	// GitHubRepositoryEnv is the environment variable key for the
	// owner/repository slug of the source repository.
	GitHubRepositoryEnv = "GITHUB_REPOSITORY"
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
	// OpenSearchImageEnv is the environment variable key for the
	// tack-opensearch image repository.
	OpenSearchImageEnv = "TACK_OPENSEARCH_IMAGE"
)

var (
	commitSHAPattern  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	errInvalidCommit  = errors.New(
		"GITHUB_SHA must be a 40-character lowercase hexadecimal commit SHA",
	)
	errInvalidRepository = errors.New("GITHUB_REPOSITORY must use owner/repository format")
)

type digestInputs struct {
	sourceRepository   string
	commitSHA          string
	outputPath         string
	actor              string
	token              string
	serverImage        string
	auditConsumerImage string
	openSearchImage    string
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
// TACK_SERVER_IMAGE, TACK_AUDIT_CONSUMER_IMAGE, and TACK_OPENSEARCH_IMAGE at
// GITHUB_SHA, prints the outputs to stdout, and appends them to GITHUB_OUTPUT.
//
// WriteDigests validates GITHUB_REPOSITORY, GITHUB_SHA, and all registry
// digests before writing output. It returns an error without writing
// GITHUB_OUTPUT if validation, registry inspection, or stdout writing
// fails.
//
// The appended output has this layout:
//
//	server_digest=sha256:<64 lowercase hex characters>
//	consumer_digest=sha256:<64 lowercase hex characters>
//	opensearch_digest=sha256:<64 lowercase hex characters>
//	dispatch_inputs=<JSON object string for workflow_dispatch inputs>
func WriteDigests(stdout io.Writer) error {
	inputs, err := readDigestInputs()
	if err != nil {
		return err
	}

	if err := validateDigestInputs(inputs); err != nil {
		return err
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

	openSearchDigest, err := client.ResolveDigest(ctx, inputs.openSearchImage, inputs.commitSHA)
	if err != nil {
		return err
	}

	dispatchInputsJSON, err := encodeDispatchInputs(
		inputs.sourceRepository,
		inputs.commitSHA,
		serverDigest,
		consumerDigest,
		openSearchDigest,
	)
	if err != nil {
		return err
	}

	content := "server_digest=" + serverDigest +
		"\nconsumer_digest=" + consumerDigest +
		"\nopensearch_digest=" + openSearchDigest +
		"\ndispatch_inputs=" + dispatchInputsJSON + "\n"

	_, err = io.WriteString(stdout, content)
	if err != nil {
		return &os.PathError{Op: "write release digests to stdout", Path: "stdout", Err: err}
	}

	return appendOutputFile(inputs.outputPath, content)
}

func validateDigestInputs(inputs digestInputs) error {
	if !repositoryPattern.MatchString(inputs.sourceRepository) {
		slog.Error(
			"release.source_repository_rejected",
			slog.String("source_repository", inputs.sourceRepository),
			slog.Any("error", errInvalidRepository),
		)

		return errInvalidRepository
	}

	if !IsCommitSHA(inputs.commitSHA) {
		slog.Error(
			"release.commit_sha_rejected",
			slog.String("commit_sha", inputs.commitSHA),
			slog.Any("error", errInvalidCommit),
		)

		return errInvalidCommit
	}

	return nil
}

func readDigestInputs() (digestInputs, error) {
	var inputs digestInputs

	for _, item := range []struct {
		key   string
		value *string
	}{
		{GitHubRepositoryEnv, &inputs.sourceRepository},
		{GitHubSHAEnv, &inputs.commitSHA},
		{GitHubOutputEnv, &inputs.outputPath},
		{GitHubActorEnv, &inputs.actor},
		{GitHubAuthEnv, &inputs.token},
		{ServerImageEnv, &inputs.serverImage},
		{AuditConsumerImageEnv, &inputs.auditConsumerImage},
		{OpenSearchImageEnv, &inputs.openSearchImage},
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
