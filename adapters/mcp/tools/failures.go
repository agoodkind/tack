package tools

import "errors"

var (
	errExpectedPROJECTNFormatEGENG42 = errors.New(
		"expected PROJECT-N format (e.g. ENG-42)",
	)
	errPropertiesMustBeAJSONObjectLikeKeyValueOrAJSON = errors.New(
		"properties must be a JSON object like {\"key\": \"value\"} or a JSON-encoded string of one",
	)
	errSequenceMustBeAPositiveInteger = errors.New(
		"sequence must be a positive integer",
	)
	errUnauthenticated = errors.New("unauthenticated")
	errUnknownArgument = errors.New("unknown argument")
)
