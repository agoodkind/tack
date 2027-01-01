package cli

import "errors"

type cliError struct{ message string }

func (failure *cliError) Error() string { return failure.message }

var (
	errGitconfigHasNoUserEmailSetItOrPassOperatorEmail = errors.New(
		"gitconfig has no user.email; set it or pass --operator-email",
	)
	errMissingOperatorEmail = errors.New(
		"operator-email is required alongside operator-id",
	)
	errOperatorFlagSourceHasNoFactory = errors.New(
		"operator flag source has no factory",
	)
	errMissingOperatorID = errors.New(
		"operator-id is required for flag identity",
	)
	errNilOperatorID = errors.New(
		"operator-id is the nil UUID, which identifies nobody",
	)
	errOperatorServiceIsRequiredForServiceIdentity = errors.New(
		"operator-service is required for service identity",
	)
	errOperatorServiceSourceHasNoFactory = errors.New(
		"operator service source has no factory",
	)
)
