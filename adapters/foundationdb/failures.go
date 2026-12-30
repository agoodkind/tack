package foundationdb

import "errors"

var (
	errAreOutsideTheSummaryBounds                  = errors.New("are outside the summary bounds")
	errAuditReadKeyDoesNotEndWithATimeAndAnEventID = errors.New(
		"audit read key does not end with a time and an event ID",
	)
	errAuthorityIDIsEmpty            = errors.New("authority ID is empty")
	errBindingIsInvalid              = errors.New("binding is invalid")
	errCannotExcludeTheNode          = errors.New("cannot exclude the node")
	errContentCursorFieldsAreInvalid = errors.New(
		"content cursor fields are invalid",
	)
	errContentPageBoundMustBeBetween = errors.New(
		"content page bound must be between",
	)
	errCounterHas                                 = errors.New("counter has")
	errCursorKeyIsOutsideTheOrganizationNodeRange = errors.New(
		"cursor key is outside the organization node range",
	)
	errDecodeChildKey                    = errors.New("decode child key")
	errDecodeExpiryKey                   = errors.New("decode expiry key")
	errDigestDiffersFromTheReceiptDigest = errors.New(
		"digest differs from the receipt digest",
	)
	errExceedsTheSignedRange      = errors.New("exceeds the signed range")
	errHasAConflictingProjection  = errors.New("has a conflicting projection")
	errHasANonStringTemplateName  = errors.New("has a non-string template name")
	errHasNoNodeIdentifier        = errors.New("has no node identifier")
	errIDBound                    = errors.New("-ID bound")
	errIndexKeyHasNoTupleElements = errors.New(
		"index key has no tuple elements",
	)
	errIndexKeyIdentifierIsNotAString = errors.New(
		"index key identifier is not a string",
	)
	errIndexNameIsRequired                         = errors.New("index name is required")
	errIsNotANonnegativeInteger                    = errors.New("is not a nonnegative integer")
	errIsNotARegisteredPolicyOrTheAuthorityIsEmpty = errors.New(
		"is not a registered policy, or the authority is empty",
	)
	errIsOutOfRange                  = errors.New("is out of range")
	errIsUsedBySeveralNodeTypes      = errors.New("is used by several node types")
	errIssuedCursorHas               = errors.New("issued cursor has")
	errIssuedCursorIdentityIsInvalid = errors.New(
		"issued cursor identity is invalid",
	)
	errIssuedDocumentIdentityIsInvalid = errors.New(
		"issued-document identity is invalid",
	)
	errIssuedDocumentKeyHas         = errors.New("issued-document key has")
	errIssuedKeyHasNoNodeIdentifier = errors.New(
		"issued key has no node identifier",
	)
	errIssuedKeyIdentityIsInvalid     = errors.New("issued key identity is invalid")
	errKeyHasNoOrganizationIdentifier = errors.New(
		"key has no organization identifier",
	)
	errLimit                                       = errors.New("limit")
	errLimitMustBeBetween1And                      = errors.New("limit must be between 1 and")
	errListEdgesOfNode                             = errors.New("list edges of node")
	errListSubtreeDeleteJobsLimitMustBeBetween1And = errors.New(
		"list subtree delete jobs: limit must be between 1 and",
	)
	errMetadataKeyIdentifiersAreNotStrings = errors.New(
		"metadata key identifiers are not strings",
	)
	errNodeRecordKeyHas                 = errors.New("node record key has")
	errNodeRecordKeyHasNoNodeIdentifier = errors.New(
		"node record key has no node identifier",
	)
	errNodeRecordKeyIdentityIsInvalid = errors.New(
		"node record key identity is invalid",
	)
	errNodeTypeKeyHasNoOrganization = errors.New(
		"node type key has no organization",
	)
	errNodeTypeKeyOrganizationIsNotAUUID = errors.New(
		"node type key organization is not a UUID",
	)
	errOpsOutboxAppendEmptyEvent                = errors.New("ops outbox append: empty event")
	errOpsOutboxMarkIsOutsideTheOutboxKeyFamily = errors.New(
		"ops outbox mark is outside the outbox key family",
	)
	errOpsOutboxTransactionWouldContain = errors.New(
		"ops outbox transaction would contain",
	)
	errOutboxBatchAppendDidNotReceiveAnyEvents = errors.New(
		"outbox batch append did not receive any events",
	)
	errOverflows                        = errors.New("overflows")
	errOverflowsAfterIncrement1         = errors.New("overflows after increment 1")
	errOwnerAndPositiveLeaseAreRequired = errors.New(
		"owner and positive lease are required",
	)
	errPropertyDefinition          = errors.New("property definition")
	errRegisteredPagesCheckForNode = errors.New(
		"registered pages check for node",
	)
	errRelationshipKeyEndIs         = errors.New("relationship key end is")
	errRelationshipKeyHas           = errors.New("relationship key has")
	errRelationshipTypeIs           = errors.New("relationship type is")
	errReverseReferenceEntry        = errors.New("reverse reference entry")
	errReverseReferenceEntryForNode = errors.New(
		"reverse reference entry for node",
	)
	errSearchAgeKeyHas               = errors.New("search age key has")
	errSearchAgeKeyIdentityIsInvalid = errors.New(
		"search age key identity is invalid",
	)
	errSearchAttemptKeyHas               = errors.New("search attempt key has")
	errSearchAttemptKeyIdentityIsInvalid = errors.New(
		"search attempt key identity is invalid",
	)
	errSearchCounterOverflowsAt            = errors.New("search counter overflows at")
	errSearchExclusionKeyHas               = errors.New("search exclusion key has")
	errSearchExclusionKeyIdentityIsInvalid = errors.New(
		"search exclusion key identity is invalid",
	)
	errSearchScanLimitMustBeBetween1And = errors.New(
		"search scan limit must be between 1 and",
	)
	errSequenceValue                     = errors.New("sequence value")
	errTheKeyDoesNotEndWithAVersionstamp = errors.New(
		"the key does not end with a versionstamp",
	)
	errTheNodeDoesNotBelongToOrg = errors.New(
		"the node does not belong to org",
	)
	errThePageExceedsItsVisitedResultOrPositionBounds = errors.New(
		"the page exceeds its visited, result, or position bounds",
	)
	errTheSessionIsNotClosing         = errors.New("the session is not closing")
	errTupleElementsWant3             = errors.New("tuple elements, want 3")
	errTupleValues                    = errors.New("tuple values")
	errTupleValuesInsteadOf4          = errors.New("tuple values instead of 4")
	errUTF8PageBoundaryDoesNotAdvance = errors.New(
		"UTF-8 page boundary does not advance",
	)
	errWorkClassHasNoIssuedDocuments = errors.New(
		"work class has no issued documents",
	)
	errWriteFenceBucket = errors.New("write fence bucket")
)
