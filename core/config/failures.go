package config

import "errors"

var (
	errOPENSEARCHMAINTENANCEPASSWORDFILEIsRequired = errors.New(
		"OPENSEARCH_MAINTENANCE_PASSWORD_FILE is required in production",
	)
	errOPENSEARCHMAINTENANCEUSERNAMEAndOPENSEARCHMAINTENANCE = errors.New(
		"OPENSEARCH_MAINTENANCE_USERNAME and OPENSEARCH_MAINTENANCE_PASSWORD_FILE are required",
	)
	errSearchAdmissionWaitMustBePositiveAndShorter = errors.New(
		"search admission wait must be positive and shorter than the search query deadline",
	)
	errSearchModelRepairIntervalStuckAgeAttemptSpacing = errors.New(
		"search model repair interval, stuck age, attempt spacing, and attempt limit must be positive",
	)
	errSearchQueryDeadlineMustBePositiveAndMustNot = errors.New(
		"search query deadline must be positive and must not exceed one minute",
	)
	errSearchReplacementPauseLimitMustExceedTheWorker = errors.New(
		"search replacement pause limit must exceed the worker lease",
	)
	errSearchRetentionThresholdsAndCheckIntervalMust = errors.New(
		"search retention thresholds and check interval must be positive",
	)
	errSearchSessionIdleTimeoutMustBePositiveAndMust = errors.New(
		"search session idle timeout must be positive and must not exceed the absolute timeout of at most one day",
	)
	errSearchWorkerLeaseMustExceedTheSliceBudgetPlus = errors.New(
		"search worker lease must exceed the slice budget plus the operation timeout",
	)
	errSearchWorkerOperationTimeoutMustBePositiveAnd = errors.New(
		"search worker operation timeout must be positive and must not exceed ten seconds",
	)
	errSearchWorkerSliceBudgetMustBePositiveAndMust = errors.New(
		"search worker slice budget must be positive and must not exceed two seconds",
	)
	errSearchWriteCompletionHorizonMustExceedTheOperation = errors.New(
		"search write completion horizon must exceed the operation timeout " +
			"and must be shorter than the replacement pause limit",
	)
)

type validationError string

func (failure validationError) Error() string { return string(failure) }
