package audit

import "errors"

var (
	errAuditNodeHistoryLatestMustBeAfterOldest = errors.New(
		"audit node history: latest must be after oldest",
	)
	errMissingHistoryIDs = errors.New(
		"audit node history: org_id and node_id required",
	)
	errMissingActorID = errors.New(
		"audit pii refs: actor_id required",
	)
	errMissingOrgID = errors.New(
		"audit pii refs: org_id required",
	)
	errAuditReaderNotConfigured       = errors.New("audit reader not configured")
	errAuditRedactActorReaderRequired = errors.New(
		"audit redact actor: reader required",
	)
	errAuditRedactActorRedactorRequired = errors.New(
		"audit redact actor: redactor required",
	)
	errCannotDecodeAManifestPartForEvent = errors.New(
		"cannot decode a manifest part for event",
	)
	errCannotDecodeManifestEvidenceForEvent = errors.New(
		"cannot decode manifest evidence for event",
	)
	errCannotDecodeTheReadEventIdentity = errors.New(
		"cannot decode the read event identity",
	)
	errCannotFindTheReadEventForTheRequestedOrganization = errors.New(
		"cannot find the read event for the requested organization",
	)
	errCannotReadManifestEvidenceForEvent = errors.New(
		"cannot read manifest evidence for event",
	)
	errCannotReadManifestPartsForEvent = errors.New(
		"cannot read manifest parts for event",
	)
	errEvent                                             = errors.New("event")
	errHasMultipleDeclarationsInTheRequestedOrganization = errors.New(
		"has multiple declarations in the requested organization",
	)
	errMultipleReadEventsMatchTheRequestedOrganization = errors.New(
		"multiple read events match the requested organization and request ID",
	)
	errReadEventLookupRequiresAnOrganizationRequest = errors.New(
		"read event lookup requires an organization, request ID, and time range",
	)
	errWasNotFoundInTheRequestedOrganization = errors.New(
		"was not found in the requested organization",
	)
)
