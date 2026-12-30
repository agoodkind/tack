package response

import "errors"

var (
	errResponseEmptyJSONPayload   = errors.New("response: empty json payload")
	errResponseInvalidJSONPayload = errors.New("response: invalid json payload")
)
