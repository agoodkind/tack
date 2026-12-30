package searchaccess

import "errors"

var (
	errDependentCursorHasNoVersionPosition = errors.New(
		"dependent cursor has no version position",
	)
	errEncodeSearchAccessKeyBytePartsMustBeNonempty = errors.New(
		"encode search access key: byte parts must be nonempty",
	)
	errEncodeSearchAccessKeyVersionAndBytePartsAre = errors.New(
		"encode search access key: version and byte parts are required",
	)
	errIndexSearchAccessInvalidVersionIdentityOrGeneration = errors.New(
		"index search access: invalid version, identity, or generation",
	)
	errInvalidVersionOrIdentity = errors.New(
		"invalid version or identity",
	)
	errSearchPolicyDependenciesAreUnavailable = errors.New(
		"search policy dependencies are unavailable",
	)
)

type validationError string

func (failure validationError) Error() string { return string(failure) }
