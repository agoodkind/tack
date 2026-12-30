package migration

import "testing"

func TestConnectionConfigClearsDefaultDatabase(t *testing.T) {
	t.Parallel()

	config, err := connectionConfig(
		"tack_audit_publisher:fixture_secret_01@tcp(tack-tidb:4000)/tack?tls=false",
	)
	if err != nil {
		t.Fatal(err)
	}

	if config.DBName != "" {
		t.Fatalf("DBName = %q, want empty", config.DBName)
	}

	if !config.ParseTime {
		t.Fatal("ParseTime = false, want true")
	}

	if got := config.Params["time_zone"]; got != "'+00:00'" {
		t.Fatalf("time_zone = %q, want %q", got, "'+00:00'")
	}

	if got := config.Params["tidb_txn_mode"]; got != "'pessimistic'" {
		t.Fatalf("tidb_txn_mode = %q, want %q", got, "'pessimistic'")
	}
}
