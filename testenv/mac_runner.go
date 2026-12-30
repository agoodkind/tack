package testenv

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"time"
)

var macRunnerImage = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Validate checks the command inputs without creating files or Docker
// resources.
//
// Both the checkout root and the evidence directory require absolute paths.
//
//	Invalid checkout root: relative/path
func (options MacTestOptions) Validate() error {
	if !filepath.IsAbs(options.Root) {
		return errRequireAnAbsoluteCheckoutRoot
	}

	if !filepath.IsAbs(options.EvidenceDirectory) {
		return errRequireANewAbsoluteEvidenceDirectory
	}

	if !macRunnerImage.MatchString(options.Image) {
		return errRequireAnImmutableLocalImageIDSha256Followed
	}

	_, _, err := macRunnerArguments(options.TestArguments)

	return err
}

// RunMacTests executes local macOS integration tests and records private
// evidence.
//
// MacTestResult includes the exit code and evidence directory.
//
//	ExitCode: 0
func RunMacTests(ctx context.Context, options MacTestOptions) (MacTestResult, error) {
	result := MacTestResult{ExitCode: 1, EvidenceDirectory: options.EvidenceDirectory, RunnerID: ""}
	if err := options.Validate(); err != nil {
		return result, err
	}

	if runtime.GOOS != "darwin" {
		return result, errRunMacRequiresLocalMacOSDockerDesktop
	}

	_, timeout, err := macRunnerArguments(options.TestArguments)
	if err != nil {
		return result, err
	}

	operator, cancel := context.WithTimeout(ctx, timeout+300*time.Second)
	defer cancel()
	prepared, err := prepareMacRunner(operator, options)
	if prepared == nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			result.ExitCode = 130
		}

		return result, err
	}

	return executeMacRunner(operator, ctx, prepared, err)
}

func prepareMacRunner(ctx context.Context, options MacTestOptions) (*macRunnerPreparation, error) {
	if err := ctx.Err(); err != nil {
		return nil, macRunnerFailure("prepare macOS test runner", err)
	}

	options.TestArguments = slices.Clone(options.TestArguments)
	command, timeout, err := macRunnerArguments(options.TestArguments)
	if err != nil {
		return nil, err
	}

	root, err := macRunnerRoot(options.Root)
	if err != nil {
		return nil, err
	}

	var prepared macRunnerPreparation
	prepared.options, prepared.root, prepared.command, prepared.timeout = options, root, command, timeout
	if err := prepared.loadCompose(ctx); err != nil {
		return nil, err
	}

	suffix, err := randomHex(ctx, runnerSuffixBytes)
	if err != nil {
		return nil, macRunnerFailure("generate runner identity", err)
	}

	prepared.name = "tack-mac-runner-" + suffix
	prepared.options.EvidenceDirectory, err = createMacRunnerEvidence(
		root,
		options.EvidenceDirectory,
	)
	if err != nil {
		return nil, err
	}

	prepared.source, err = captureMacRunnerSource(root, prepared.options.EvidenceDirectory)
	if err != nil {
		return &prepared, err
	}

	prepared.sourceCaptured = true
	prepared.service.Environment["TACK_TEST_SOURCE_REVISION"] = &prepared.source.revision
	if err := prepared.writeSourceEvidence(); err != nil {
		return &prepared, err
	}

	if err := prepared.verifySources(); err != nil {
		return &prepared, err
	}

	if err := ctx.Err(); err != nil {
		return &prepared, macRunnerFailure("complete macOS runner preparation", err)
	}

	return &prepared, nil
}
