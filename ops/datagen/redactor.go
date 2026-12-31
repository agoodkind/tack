package datagen

import (
	"context"

	"github.com/google/uuid"
	"goodkind.io/tack/adapters/tidb"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
)

// actorRedactorFor returns the host redaction path for the configured reader
// and redactor DSNs, or nil when either is unset.
func actorRedactorFor(cfg *config.Config) ActorRedactor {
	if cfg.AuditReaderDSN == "" || cfg.AuditRedactorDSN == "" {
		return nil
	}

	return func(ctx context.Context, orgID, actorID uuid.UUID) (audit.ActorRedaction, error) {
		readerPool, err := tidb.NewPool(ctx, cfg.AuditReaderDSN)
		if err != nil {
			return audit.ActorRedaction{}, loggedError(
				ctx,
				"qa datagen: open TiDB reader pool from AUDIT_READER_DSN",
				err,
			)
		}

		reader, err := tidbaudit.NewTiDBReader(ctx, readerPool)
		if err != nil {
			_ = readerPool.Close()

			return audit.ActorRedaction{}, loggedError(
				ctx,
				"qa datagen: open audit reader from AUDIT_READER_DSN",
				err,
			)
		}
		defer reader.Close()

		redactorPool, err := tidb.NewPool(ctx, cfg.AuditRedactorDSN)
		if err != nil {
			return audit.ActorRedaction{}, loggedError(
				ctx,
				"qa datagen: open TiDB redactor pool from AUDIT_REDACTOR_DSN",
				err,
			)
		}

		redactor, err := tidbaudit.NewTiDBRedactor(ctx, redactorPool)
		if err != nil {
			_ = redactorPool.Close()

			return audit.ActorRedaction{}, loggedError(ctx, "qa datagen: open audit redactor", err)
		}
		defer redactor.Close()

		redaction, err := tidbaudit.RedactActorInOrg(ctx, reader, redactor, orgID, actorID)
		if err != nil {
			return audit.ActorRedaction{}, loggedError(ctx, "qa datagen: redact actor", err)
		}

		return redaction, nil
	}
}
