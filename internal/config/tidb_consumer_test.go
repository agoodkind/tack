package config

import (
	"strings"
	"testing"
)

func TestTiDBConsumerRequiresSeparateConnections(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("TACK_SQL_BACKEND", SQLBackendTiDB)
	t.Setenv("AUDIT_CONSUMER_KAFKA_BROKERS", "kafka:9092")
	t.Setenv("AUDIT_CONSUMER_YUGABYTE_DSN", "")
	t.Setenv("AUDIT_CONSUMER_TIDB_WRITER_DSN", "writer@tcp(tidb:4000)/tack")
	t.Setenv("AUDIT_CONSUMER_TIDB_PUBLISHER_DSN", "")

	if _, err := LoadAuditConsumerSettings(); err == nil ||
		!strings.Contains(err.Error(), "AUDIT_CONSUMER_TIDB_PUBLISHER_DSN") {
		t.Fatalf("missing publisher connection returned %v", err)
	}

	t.Setenv("AUDIT_CONSUMER_TIDB_PUBLISHER_DSN", "publisher@tcp(tidb:4000)/tack")
	settings, err := LoadAuditConsumerSettings()
	if err != nil {
		t.Fatalf("load TiDB audit consumer: %v", err)
	}

	if settings.TiDBPublisherDSN == settings.TiDBWriterDSN || settings.YugabyteDSN != "" {
		t.Fatal("TiDB consumer did not select the configured writer and publisher")
	}
}
