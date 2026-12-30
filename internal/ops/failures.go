package ops

import "errors"

type opsError struct{ message string }

func (failure *opsError) Error() string { return failure.message }

var (
	errAStatementIsRequired       = errors.New("a statement is required")
	errMissingAccountableOperator = errors.New(
		"act-as by --operator-service requires --operator-id and --operator-email for the accountable operator",
	)
	errActiveFoundationDBBackupDoesNotIdentifyATimestamp = errors.New(
		"active FoundationDB backup does not identify a timestamp run",
	)
	errApplyTheNodeIntegrityManifestTheOperatorPrincipal = errors.New(
		"apply the node integrity manifest: the operator principal is missing",
	)
	errApplyTheOrphanBackfillTheOperatorPrincipalIs = errors.New(
		"apply the orphan backfill: the operator principal is missing",
	)
	errAuditOutboxDoesNotSupportIdempotentRepairWrites = errors.New(
		"audit outbox does not support idempotent repair writes",
	)
	errBackupOperationRequiresTACKBACKUPROOT = errors.New(
		"backup operation requires TACK_BACKUP_ROOT",
	)
	errBackupRetentionRequiresAPositiveKeepDaysValue = errors.New(
		"backup retention requires a positive --keep-days value",
	)
	errBackupRetentionRequiresAnAuditStepRecorder = errors.New(
		"backup retention requires an audit step recorder",
	)
	errBackupRetentionRequiresTheS3EndpointBucketAccess = errors.New(
		"backup retention requires the S3 endpoint, bucket, access key, and secret key",
	)
	errBlobstoreDestinationRequiresS3AccessKeyAndSecret = errors.New(
		"blobstore destination requires S3 access key and secret key",
	)
	errBucketsInitTACKBACKUPS3ACCESSKEYIDAndTACKBACKUP = errors.New(
		"buckets-init: TACK_BACKUP_S3_ACCESS_KEY_ID and TACK_BACKUP_S3_SECRET_ACCESS_KEY are required",
	)
	errBucketsInitTACKBACKUPS3ENDPOINTIsRequired = errors.New(
		"buckets-init: TACK_BACKUP_S3_ENDPOINT is required",
	)
	errEncodeNativeRetentionCredentials = errors.New(
		"encode native retention credentials",
	)
	errEndpointIsEmpty                                  = errors.New("endpoint is empty")
	errFdbContinuousInitRequiresTACKBACKUPFDBCONTINUOUS = errors.New(
		"fdb-continuous-init requires TACK_BACKUP_FDB_CONTINUOUS=true",
	)
	errFoundationDBRetentionRequiresAnAbsoluteTACK = errors.New(
		"FoundationDB retention requires an absolute TACK_OPS_FDB_CLUSTER_DIR",
	)
	errFoundationDBStatusDoesNotEstablishAnActiveOr = errors.New(
		"FoundationDB status does not establish an active or closed backup identity",
	)
	errFoundationDBTimestampConversionDidNotReport = errors.New(
		"FoundationDB timestamp conversion did not report the retained version",
	)
	errFoundationDBTimestampConversionReportedAnInvalid = errors.New(
		"FoundationDB timestamp conversion reported an invalid version",
	)
	errFoundationDBTimestampConversionReportedMultiple = errors.New(
		"FoundationDB timestamp conversion reported multiple versions",
	)
	errLimitMustBeAtLeast1 = errors.New(
		"--limit must be at least 1",
	)
	errManifestEntryHasAnEmptyOrganizationOrProperty = errors.New(
		"manifest entry has an empty organization or property definition ID",
	)
	errNoCoordinatorAddressesGiven = errors.New(
		"no coordinator addresses given",
	)
	errNodeTypeAndNameAreRequired = errors.New(
		"--node-type and --name are required",
	)
	errOpsAuditConsumerOffsetsNeedsAUDITREADERDSNAnd = errors.New(
		"ops audit consumer-offsets needs AUDIT_READER_DSN and AUDIT_KAFKA_BROKERS",
	)
	errParseActiveFoundationDBBackupIdentity = errors.New(
		"parse active FoundationDB backup identity",
	)
	errPrivateContainerFileRequiresABaseFilename = errors.New(
		"private container file requires a base filename",
	)
	errProjectionManifestContainsTrailingJSON = errors.New(
		"projection manifest contains trailing JSON",
	)
	errProjectionManifestEntriesMustBeSortedByOrganization = errors.New(
		"projection manifest entries must be sorted by organization and property definition",
	)
	errProjectionManifestLacksClosingArray = errors.New(
		"projection manifest lacks closing array",
	)
	errProjectionManifestMustBeAJSONArray = errors.New(
		"projection manifest must be a JSON array",
	)
	errPropertyDefinitionScanCursorDidNotAdvance = errors.New(
		"property definition scan cursor did not advance",
	)
	errProvisionFdbIsNotConfiguredAndAllowFdbInitWas = errors.New(
		"provision: fdb is not configured and --allow-fdb-init was not passed; " +
			"pass it ONLY on a truly fresh environment, NEVER on prod",
	)
	errRestoreVersionTACKBACKUPS3ENDPOINTACCESSKEY = errors.New(
		"restore-version: TACK_BACKUP_S3_ENDPOINT, _ACCESS_KEY_ID, and _SECRET_ACCESS_KEY are required",
	)
	errRetentionBackupURLDoesNotIdentifyACredential = errors.New(
		"retention backup URL does not identify a credential account",
	)
	errRetentionRequiresAValidNativeObjectStoreHost = errors.New(
		"retention requires a valid native object-store host",
	)
	errScannedNilPropertyDefinition = errors.New(
		"scanned nil property definition",
	)
	errStalenessCheckObjectStoreConfigurationIsIncomplete = errors.New(
		"staleness-check: object store configuration is incomplete; set " +
			"TACK_BACKUP_S3_ENDPOINT, TACK_BACKUP_S3_ACCESS_KEY_ID, and " +
			"TACK_BACKUP_S3_SECRET_ACCESS_KEY",
	)
	errTheDeadLetterReplayNeedsAUDITKAFKABROKERS = errors.New(
		"the dead-letter replay needs AUDIT_KAFKA_BROKERS",
	)
)
