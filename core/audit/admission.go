package audit

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	// ReadRecoveryBuckets is the number of recovery buckets.
	ReadRecoveryBuckets = 64
	// ReadRecoveryScanLimit is the number of expired candidates in one scan.
	ReadRecoveryScanLimit = 32
	// ReadLease is the lease duration after admission or renewal.
	ReadLease = 30 * time.Second
	// ReadRenewInterval is the time between two renewals of an active read.
	ReadRenewInterval = 10 * time.Second
	// ReadAdmissionRetryWindow is the time after the first admission during
	// which a retry of the same admission succeeds.
	ReadAdmissionRetryWindow = 30 * time.Second
	// ReadReceiptRetention is the time a receipt remains after publication
	// before cleanup may delete it.
	ReadReceiptRetention = time.Hour
	// ReadCleanupBatch limits the number of published receipts each cleanup call
	// deletes.
	ReadCleanupBatch = 256
	// ReadFirstGeneration is the generation of a new owner.
	ReadFirstGeneration uint64 = 1
	// readRecoveryErrorCode is the error code of an event that recovery saves.
	readRecoveryErrorCode = "read_owner_expired"
)

var (
	// ErrReadOwnerLost reports that the token does not own the pending read.
	ErrReadOwnerLost = errors.New("audit read: the token does not own the pending read")
	// ErrReadAdmissionExpired reports an admission retry after its deadline.
	ErrReadAdmissionExpired = errors.New("audit read: the admission retry deadline passed")
	// ErrReadIdentityChanged reports a final event that changes fields that must
	// match the template.
	ErrReadIdentityChanged = errors.New(
		"audit read: the final event changes fields that must match the admission template",
	)
)

// ReadToken identifies one owner of one pending read.
type ReadToken struct {
	EventID, Owner    uuid.UUID
	Generation        uint64
	AdmissionDeadline time.Time
}

// ReadAdmission contains the owner token and event template for BeginRead.
type ReadAdmission struct {
	Token    ReadToken
	Template Event
}

// ReadCompletion contains the owner token, final event, ordered targets, and
// digest. EncodeEvent computes the transport digest from the event and
// targets.
type ReadCompletion struct {
	Token   ReadToken
	Event   Event
	Targets []Target
	Digest  string
}

// PublishedRead identifies one read event that Kafka acknowledged.
type PublishedRead struct {
	EventID uuid.UUID
	Digest  string
}

// ReadLifecycle stores pending reads and their terminal receipts.
type ReadLifecycle interface {
	BeginRead(ctx context.Context, admission ReadAdmission) (ReadToken, error)
	RenewRead(ctx context.Context, token ReadToken) error
	FinalizeRead(ctx context.Context, completion ReadCompletion) error
	RecoverExpired(ctx context.Context, bucket uint16, limit int) (int, error)
	AcknowledgePublished(ctx context.Context, reads []PublishedRead) error
	CleanupPublished(ctx context.Context, bucket uint16, limit int) (int, error)
}

// ReadBucket returns the first SHA-256 byte of the event ID modulo
// ReadRecoveryBuckets.
//
// Recovery workers use a stable bucket for each event.
//
//	event ID -> SHA-256 -> bucket
func ReadBucket(eventID uuid.UUID) uint16 {
	digest := sha256.Sum256(eventID[:])

	return uint16(digest[0]) % ReadRecoveryBuckets
}

// NewReadOwner returns a random owner ID for one admission.
//
// The owner distinguishes attempts for one event.
//
//	01950000-0000-4000-8000-000000000001
func NewReadOwner() uuid.UUID {
	return uuid.New()
}

// ValidateReadAdmission checks that the template is a format 2 read event
// with the token's event ID, an owner, an organization, an operation, and a
// start time.
//
// A missing owner prevents admission.
//
//	Owner: uuid.Nil
func ValidateReadAdmission(admission ReadAdmission) error {
	template := admission.Template
	eventContext := template.Context
	switch {
	case admission.Token.EventID == uuid.Nil || admission.Token.Owner == uuid.Nil:
		return errAuditReadAdmissionEventIDAndOwnerMustNotBeNil
	case template.EventID != admission.Token.EventID:
		return validationError(
			fmt.Sprintf(
				"audit read admission %s: template event ID differs from the token",
				admission.Token.EventID,
			),
		)
	case eventContext.AuditFormatVersion != AuditFormatComplete:
		return validationError(
			fmt.Sprintf("audit read admission %s: template requires format 2", template.EventID),
		)
	case eventContext.OperationClass != OperationRead || eventContext.Phase != PhaseRead:
		return validationError(
			fmt.Sprintf(
				"audit read admission %s: template requires the read class and phase",
				template.EventID,
			),
		)
	case eventContext.OrgID == uuid.Nil || eventContext.OperationID == uuid.Nil || eventContext.StartedAt.IsZero():
		return validationError(
			fmt.Sprintf(
				"audit read admission %s: template requires an organization, an operation, and a start time",
				template.EventID,
			),
		)
	case eventContext.Target == nil:
		return validationError(
			fmt.Sprintf("audit read admission %s: template requires a target", template.EventID),
		)
	}

	return nil
}
