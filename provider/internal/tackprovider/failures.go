package tackprovider

import (
	"errors"
	"fmt"
)

type importError struct {
	identifier string
	reason     error
}

func (failure *importError) Error() string {
	return fmt.Sprintf("import ID %q %s", failure.identifier, failure.reason)
}

var (
	errUnknownNode           = errors.New("must be known when the provider runs Configure")
	errCommandExitedWithCode = errors.New("command exited with code")
	errInvalidImportID       = errors.New("does not match the form `<node>/<vmid>:<install_dir>`")
	errMissingOperatorEmail  = errors.New(
		"operator.email is empty. The operator configuration requires the accountable person's email",
	)
	errMissingSession     = errors.New("operator.service requires operator.session")
	errMissingService     = errors.New("operator.session requires operator.service")
	errReadNodes          = errors.New("read the nodes argument")
	errTrailingStatusData = errors.New(
		"stdout contains additional data after the status document",
	)
	errUnknownOperator = errors.New(
		"the operator arguments must be known when the provider runs Configure",
	)
	errMissingOperator = errors.New("the provider configuration requires the operator block")
	errMissingResult   = errors.New("the status document does not contain a result member")
	errInvalidVMID     = errors.New("which is not a positive integer")
)
