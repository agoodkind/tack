package clispec

import "errors"

type clispecError struct{ message string }

func (failure *clispecError) Error() string { return failure.message }

var (
	errAuditOutboxIsNil            = errors.New("audit outbox is nil")
	errAuditSpecMustDeclareAVerb   = errors.New("audit spec must declare a verb")
	errOperatorIdentitySourceIsNil = errors.New("operator identity source is nil")
	errOperatorPrincipalIDIsNil    = errors.New("operator principal ID is nil")
)
