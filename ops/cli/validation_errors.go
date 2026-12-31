package cli

import "errors"

var (
	errMissingGitConfigPath = errors.New("HOME is not set and GIT_CONFIG_GLOBAL is empty")
	errMissingAgentSession  = errors.New(
		"--operator-service with --operator-id requires --operator-session; an " +
			"agent action records its session",
	)
	errSessionWithoutService = errors.New(
		"--operator-session requires --operator-service; only a service identity " +
			"records a session",
	)
)
