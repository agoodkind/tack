package audit

import "errors"

var (
	errAuditChangeRecordChangeRequiresAnEventID = errors.New(
		"audit change: record change requires an event ID",
	)
	errAuditEventHeaderIsNotAManifestMessage = errors.New(
		"audit event header is not a manifest message",
	)
	errAuditExportReaderRequired = errors.New(
		"audit export: reader required",
	)
	errAuditExportSigningKeyRequired = errors.New(
		"audit export: signing key required",
	)
	errAuditOutboxIsNil                  = errors.New("audit outbox is nil")
	errAuditQueryOldestAndLatestRequired = errors.New(
		"audit query: oldest and latest required",
	)
	errAuditQueryOrgIDRequired = errors.New(
		"audit query: org_id required",
	)
	errAuditReadAdmissionEventIDAndOwnerMustNotBeNil = errors.New(
		"audit read admission: event ID and owner must not be nil",
	)
	errAuditSigningKeyNotEd25519 = errors.New(
		"audit signing key: not ed25519",
	)
	errAuditSigningKeyNotPEM                 = errors.New("audit signing key: not PEM")
	errAuditSigningKeyPublicHalfIsNotEd25519 = errors.New(
		"audit signing key: public half is not ed25519",
	)
	errAuditSpecDefinitionRequiresAVerb = errors.New(
		"audit spec: definition requires a verb",
	)
	errChangePhaseEventRequiresAnOldOrNewValue = errors.New(
		"change phase event requires an old or new value",
	)
	errChangePhaseEventRequiresTheCompletedOutcome = errors.New(
		"change phase event requires the completed outcome",
	)
	errCompletedOrPartiallyCompletedReadRequiresRead = errors.New(
		"completed or partially completed read requires read evidence",
	)
	errCompletionTimeCannotPrecedeTheStartTime = errors.New(
		"completion time cannot precede the start time",
	)
	errCursorIsNotANextCursorFromAPreviousPage = errors.New(
		"cursor is not a next_cursor from a previous page",
	)
	errDeltaHasAnInvalidProtectedReference = errors.New(
		"delta has an invalid protected reference",
	)
	errEncodeAuditEventEventIDIsMissing = errors.New(
		"encode audit event: event ID is missing",
	)
	errEventEntityTypeAndIDMustMatchTheTargetKindAnd = errors.New(
		"event entity type and ID must match the target kind and ID",
	)
	errExternalIntentRequiresFormat2TheExternalClass = errors.New(
		"external intent requires format 2, the external class, and the intent phase",
	)
	errExternalTargetRequiresReference = errors.New(
		"external target requires Reference",
	)
	errFormat0EventCannotSetFormat2ContextFields = errors.New(
		"format 0 event cannot set format 2 context fields",
	)
	errFormat0EventCannotSetProtectedValues = errors.New(
		"format 0 event cannot set protected values",
	)
	errFormat0EventCannotUseTheUnauthenticatedActor = errors.New(
		"format 0 event cannot use the unauthenticated actor kind",
	)
	errFormat2EventOutcomeRequired = errors.New(
		"format 2 event: outcome required",
	)
	errFormat2EventRequiresAKnownActorKindAndANonNil = errors.New(
		"format 2 event requires a known actor kind and a non-nil actor ID",
	)
	errFormat2EventRequiresATarget = errors.New(
		"format 2 event requires a target",
	)
	errFormat2EventRequiresAnEventIDAVerbAndAnOccurrence = errors.New(
		"format 2 event requires an event ID, a verb, and an occurrence time",
	)
	errFormat2EventRequiresAnOrgIDAnOperationIDAnd = errors.New(
		"format 2 event requires an org ID, an operation ID, and a start time",
	)
	errFormat2OutcomePartiallyCompletedRequiresAtLeast = errors.New(
		"format 2 outcome partially_completed requires at least one committed step in CommittedSteps",
	)
	errHasReadEvidenceThatDoesNotMatchItsReadTargets = errors.New(
		"has read evidence that does not match its read targets",
	)
	errHasReadTargetsWithoutReadEvidence = errors.New(
		"has read targets without read evidence",
	)
	errIntentPhaseEventRequiresThePendingOutcome = errors.New(
		"intent phase event requires the pending outcome",
	)
	errNodeTargetRequiresIDAndNodeType = errors.New(
		"node target requires ID and NodeType",
	)
	errOnlyAResourceTargetCanStateAnOwner = errors.New(
		"only a resource target can state an owner",
	)
	errOnlyReadClassEventsCanSetReadEvidence = errors.New(
		"only read class events can set read evidence",
	)
	errProtectedValuesRequireATarget = errors.New(
		"protected values require a target",
	)
	errReadClassEventCannotSetADelta = errors.New(
		"read class event cannot set a delta",
	)
	errReadEvidenceRequiresAValidPayloadSHA256Digest = errors.New(
		"read evidence requires a valid payload SHA-256 digest and a payload format",
	)
	errReadEvidenceWithReturnedIdentitiesRequiresA = errors.New(
		"read evidence with returned identities requires a valid manifest SHA-256 digest",
	)
	errRelationshipTargetRequiresSourceIDTargetIDAnd = errors.New(
		"relationship target requires SourceID, TargetID, and RelationType",
	)
	errResourceTargetRequiresURI = errors.New(
		"resource target requires URI",
	)
	errStepRequiresATarget                            = errors.New("step requires a target")
	errTerminalEventsRequireACompletionTimeAndPending = errors.New(
		"terminal events require a completion time and pending events cannot set one",
	)
	errUnauthenticatedActorRequiresANilActorIDAndThe = errors.New(
		"unauthenticated actor requires a nil actor ID and the system org",
	)
	errUnexpectedDataAfterTheEventEnvelope = errors.New(
		"unexpected data after the event envelope",
	)
	errUnsuccessfulEventErrorRequiresACode = errors.New(
		"unsuccessful event error requires a code",
	)
)

type validationError string

func (failure validationError) Error() string { return string(failure) }
