package search

import "errors"

type searchError struct{ message string }

func (failure *searchError) Error() string { return failure.message }

var (
	errDocumentIDIsRequired          = errors.New("document ID is required")
	errMLModelIDIsEmpty              = errors.New("ML model ID is empty")
	errMLTaskIDIsEmpty               = errors.New("ML task ID is empty")
	errModelDefinesAnInlineConnector = errors.New(
		"model defines an inline connector",
	)
	errModelPlacementHasNoEligibleDeployedWorkerNode = errors.New(
		"model placement has no eligible deployed worker node",
	)
	errOpenSearchReplicasMustBeNonnegative = errors.New(
		"OpenSearch replicas must be nonnegative",
	)
	errOpenSearchReturnedAnEmptyClusterSettingsResponse = errors.New(
		"OpenSearch returned an empty cluster settings response",
	)
	errOpenSearchReturnedNoMLResponse = errors.New(
		"OpenSearch returned no ML response",
	)
	errOpenSearchReturnedNoSearchResponse = errors.New(
		"OpenSearch returned no search response",
	)
	errPageWriteRequiresAServingIndex = errors.New(
		"page write requires a serving index",
	)
	errPredictQueryTokensOpenSearchReturnedNoResponse = errors.New(
		"predict query tokens: OpenSearch returned no response",
	)
	errPredictionMustReturnExactlyOneTokenWeightMap = errors.New(
		"prediction must return exactly one token-weight map",
	)
	errRegisterPinnedOpenSearchModelTaskIDIsEmpty = errors.New(
		"register pinned OpenSearch model: task ID is empty",
	)
	errSearchCAIsInvalid            = errors.New("search CA is invalid")
	errSearchCredentialsAreRequired = errors.New(
		"search credentials are required",
	)
	errInvalidSearchEndpoint = errors.New(
		"search endpoint must be one https URL",
	)
	errSearchIndexRequiresAMappingVersion = errors.New(
		"search index requires a mapping version",
	)
	errSearchIndexRequiresARegisteredModelID = errors.New(
		"search index requires a registered model ID",
	)
	errSearchTimeoutAndRetriesMustBeValid = errors.New(
		"search timeout and retries must be valid",
	)
	errSequenceNumberAndPrimaryTermAreRequired = errors.New(
		"sequence number and primary term are required",
	)
	errStatisticsAreAbsent                               = errors.New("statistics are absent")
	errTheMappingDoesNotRecordThePinnedModelAndTokenizer = errors.New(
		"the mapping does not record the pinned model and tokenizer",
	)
)
