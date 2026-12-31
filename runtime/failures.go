package runtime

import "errors"

var (
	errOPENSEARCHENDPOINTIsNotSet = errors.New(
		"OPENSEARCH_ENDPOINT is not set",
	)
	errOPENSEARCHPUBLICENABLEDRequiresOPENSEARCHENDPOINT = errors.New(
		"OPENSEARCH_PUBLIC_ENABLED requires OPENSEARCH_ENDPOINT",
	)
)
