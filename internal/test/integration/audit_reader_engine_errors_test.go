package integration_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	auditadapter "goodkind.io/tack/internal/audit"
)

func TestAuditReaderKeepsEngineErrorMatching(t *testing.T) {
	ledger := startNodeAuditLedger(t)
	if _, err := ledger.reader.GetByID(t.Context(), uuid.Must(uuid.NewV7())); !errors.Is(
		err,
		sql.ErrNoRows,
	) {
		t.Errorf("Reader.GetByID error = %v, want sql.ErrNoRows", err)
	}

	now := clock.Now()
	filter := audit.QueryFilter{
		OrgID:     audit.SystemOrgID(),
		Oldest:    now.Add(-time.Hour),
		Latest:    now.Add(time.Hour),
		Action:    "",
		ActorID:   uuid.Nil,
		EntityID:  uuid.Nil,
		RequestID: "",
		TraceID:   "",
		Limit:     1,
	}
	withoutAccessPool := tidbtest.Engine.TiDBPool(t, ledgerLoginDSN(t, ledger, lastChangeAppRole))
	withoutAccess, err := auditadapter.NewTiDBReader(t.Context(), withoutAccessPool)
	if err != nil {
		t.Fatalf("open the reader without audit read access: %v", err)
	}

	t.Cleanup(withoutAccess.Close)
	_, denied := withoutAccess.Query(t.Context(), filter)
	if denied == nil ||
		!strings.Contains(denied.Error(), "TiDB audit reader operation failed (server code 1142)") {
		t.Errorf("Reader.Query error = %v, want TiDB reader server code 1142", denied)
	}

	parsed, err := mysql.ParseDSN(tidbtest.Engine.TiDB(t))
	if err != nil {
		t.Fatalf("parse the TiDB DSN: %v", err)
	}

	parsed.User = "nobody"
	parsed.Passwd = readerConnectSecret
	refusedDB, err := sql.Open("mysql", parsed.FormatDSN())
	if err != nil {
		t.Fatalf("open the refused SQL handle: %v", err)
	}

	t.Cleanup(func() { _ = refusedDB.Close() })
	_, openErr := auditadapter.NewTiDBReader(t.Context(), refusedDB)
	if openErr == nil ||
		!strings.Contains(
			openErr.Error(),
			"TiDB audit reader operation failed (server code 1045)",
		) {
		t.Errorf("audit.NewTiDBReader refused login error = %v, want server code 1045", openErr)
	}

	if openErr != nil && strings.Contains(openErr.Error(), readerConnectSecret) {
		t.Errorf("refused login error %q contains the password", openErr)
	}
}
