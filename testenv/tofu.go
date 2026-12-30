package testenv

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path"
	"time"
)

// tofuCommandTimeout bounds one command run in an OpenTofu host.
const tofuCommandTimeout = 10 * time.Minute

// tofuDirectoryBytes is the random size of the working directory name.
const tofuDirectoryBytes = 8

// OpenTofuHost runs commands in the container that this test process runs
// in, through the Docker SDK. Directory is a new working directory inside
// that container. The runner image must contain the tofu executable and
// any provider the commands use, and the container is removed with the
// runner.
type OpenTofuHost struct {
	name string
	// Directory is an absolute path in the container that only this host uses.
	Directory string
}

// StartOpenTofuHost returns a host for the runner container. The test
// fails when the process does not run in a container.
//
// Commands run inside the test runner container.
//
//	Effect: The host has a new working directory.
func StartOpenTofuHost(testCase T) OpenTofuHost {
	testCase.Helper()
	skipWhenShort(testCase)
	ctx, cancel := context.WithTimeout(testCase.Context(), provisionTimeout)
	defer cancel()
	runner, err := RunnerContainer(ctx)
	if err != nil {
		failWith(testCase, err)
	}

	if runner == "" {
		failWith(testCase, errTheTestProcessDoesNotRunInAContainerAndOpenTofu)
	}

	suffix, err := randomHex(ctx, tofuDirectoryBytes)
	if err != nil {
		failWith(testCase, err)
	}

	return OpenTofuHost{name: runner, Directory: path.Join("/tmp", "tack-tofu-"+suffix)}
}

// Run runs the command in the container with the KEY=VALUE entries in
// environment and returns the combined output and the exit code.
//
// A successful command returns a zero exit code.
//
//	Exit code: 0
func (host OpenTofuHost) Run(testCase T, environment []string, command ...string) (string, int) {
	testCase.Helper()
	ctx, cancel := context.WithTimeout(testCase.Context(), tofuCommandTimeout)
	defer cancel()
	cli, err := dockerClient(ctx)
	if err != nil {
		failWith(testCase, err)
	}

	defer func() { _ = cli.Close() }()
	output, code, err := execInContainerWithEnv(ctx, cli, host.name, command, environment)
	if err != nil {
		failWith(testCase, err)
	}

	return output, code
}

// WriteFile writes contents to an absolute path in the container.
//
// A write failure stops the test before the next OpenTofu command.
//
//	File contents: example
func (host OpenTofuHost) WriteFile(testCase T, filePath string, contents []byte) {
	testCase.Helper()
	ctx, cancel := context.WithTimeout(testCase.Context(), tofuCommandTimeout)
	defer cancel()
	cli, err := dockerClient(ctx)
	if err != nil {
		failWith(testCase, err)
	}

	defer func() { _ = cli.Close() }()
	if err := writeContainerFile(ctx, cli, host.name, filePath, contents); err != nil {
		failWith(testCase, err)
	}
}

// ReadFile returns the contents of one regular file in the container.
//
// ReadFile stops the test if Docker cannot read the file.
//
//	File contents: example
func (host OpenTofuHost) ReadFile(testCase T, filePath string) []byte {
	testCase.Helper()
	ctx, cancel := context.WithTimeout(testCase.Context(), tofuCommandTimeout)
	defer cancel()
	cli, err := dockerClient(ctx)
	if err != nil {
		failWith(testCase, err)
	}

	defer func() { _ = cli.Close() }()
	contents, err := readContainerFile(ctx, cli, host.name, filePath)
	if err != nil {
		failWith(testCase, err)
	}

	return contents
}

// failWith writes err to the test output and stops the test.
func failWith(t T, err error) {
	t.Helper()
	slog.Error("testenv.tofu.failed", slog.String("err", err.Error()))
	_, _ = io.WriteString(t.Output(), fmt.Sprintf("testenv: %v\n", err))
	t.FailNow()
}
