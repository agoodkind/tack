package datagen

import (
	"strings"
	"testing"

	"goodkind.io/tack/internal/config"
)

func TestValidateTargetRejectsEmptyAllowTarget(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		DatabaseURL: "user@tcp(tidb:4000)/tack",
	}
	err := ValidateTarget(cfg)
	if err == nil || !strings.Contains(err.Error(), "TACK_DATAGEN_ALLOW_TARGET") {
		t.Fatalf("ValidateTarget() error = %v, want missing-marker refusal", err)
	}
}

func TestValidateTargetAllowsQA(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		DatabaseURL:        "user@tcp(tidb:4000)/tack",
		DatagenAllowTarget: " QA ",
	}
	if err := ValidateTarget(cfg); err != nil {
		t.Fatalf("ValidateTarget() error = %v", err)
	}
}

func TestValidateTargetRejectsProductionDespiteAllowTarget(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name      string
		configure func(*config.Config, string)
		value     string
	}{
		{
			name:      "database hostname",
			configure: setDatabaseURL,
			value:     "user@tcp(tack.home.goodkind.io:4000)/tack",
		},
		{
			name:      "database IPv6",
			configure: setDatabaseURL,
			value:     "user@tcp([3d06:bad:b01::117]:4000)/tack",
		},
		{
			name:      "database expanded IPv6",
			configure: setDatabaseURL,
			value:     "user@tcp([3d06:0bad:0b01:0:0:0:0:117]:4000)/tack",
		},
		{
			name:      "audit reader",
			configure: setAuditReaderDSN,
			value:     "user@tcp(tack.home.goodkind.io:4000)/tack",
		},
		{
			name:      "audit redactor",
			configure: setAuditRedactorDSN,
			value:     "user@tcp(tack.home.goodkind.io:4000)/tack",
		},
		{
			name:      "audit Kafka",
			configure: setAuditKafkaBrokers,
			value:     "kafka:9092,[3d06:0bad:0b01:0:0:0:0:117]:9092",
		},
	}
	for _, testCase := range testCases {
		t.Run(
			testCase.name,
			func(t *testing.T) {
				cfg := &config.Config{
					DatabaseURL:        "user@tcp(tidb:4000)/tack",
					DatagenAllowTarget: "qa",
				}
				testCase.configure(cfg, testCase.value)
				err := ValidateTarget(cfg)
				if err == nil || !strings.Contains(err.Error(), "production") {
					t.Fatalf("ValidateTarget() error = %v, want production refusal", err)
				}
			},
		)
	}
}

func setDatabaseURL(cfg *config.Config, value string) { cfg.DatabaseURL = value }

func setAuditReaderDSN(cfg *config.Config, value string) { cfg.AuditReaderDSN = value }

func setAuditRedactorDSN(cfg *config.Config, value string) { cfg.AuditRedactorDSN = value }

func setAuditKafkaBrokers(cfg *config.Config, value string) {
	cfg.AuditKafkaBrokers = value
}

func TestValidateTargetRejectsUnknownAllowTarget(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		DatabaseURL:        "user@tcp(tidb:4000)/tack",
		DatagenAllowTarget: "staging",
	}
	if err := ValidateTarget(cfg); err == nil {
		t.Fatal("ValidateTarget() error = nil, want unknown-marker refusal")
	}
}
