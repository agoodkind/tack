package ops

import (
	"fmt"
)

type endpointBracketUnclosedError struct {
	Endpoint string
}

func (failure endpointBracketUnclosedError) Error() string {
	return fmt.Sprintf("endpoint %q opens an IPv6 bracket but does not close it", failure.Endpoint)
}

type endpointHostMissingError struct {
	Endpoint string
}

func (failure endpointHostMissingError) Error() string {
	return fmt.Sprintf("endpoint %q does not include a host after the scheme", failure.Endpoint)
}
