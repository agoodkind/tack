package ops_test

import (
	"bytes"
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	auditadapter "goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/ops"
	"goodkind.io/tack/testenv"
	"goodkind.io/tack/testenv/opsoutbox"
)

const backupOperationLockName = ".backup-operation.lock"

type retentionCommandFixture struct {
	store   *retentionObjectStore
	config  *config.Config
	pool    *sql.DB
	service string
	cutoff  time.Time
}

func newRetentionCommandFixture(t *testing.T) *retentionCommandFixture {
	t.Helper()
	bucket := testenv.ObjectStore(t)
	cfg := &config.Config{
		BackupRoot:         t.TempDir(),
		BackupS3Endpoint:   bucket.Endpoint,
		BackupS3Region:     bucket.Region,
		BackupS3BucketMain: bucket.Bucket,
		BackupS3AccessKey:  bucket.AccessKey,
		BackupS3SecretKey:  bucket.SecretKey,
	}
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(bucket.Endpoint),
		Region:       bucket.Region,
		UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider(
			bucket.AccessKey,
			bucket.SecretKey,
			"",
		),
	})
	pool := tidbtest.Engine.TiDBPool(t, tidbtest.Engine.TiDB(t))
	now := time.Date(2026, time.October, 23, 12, 0, 0, 0, time.UTC)
	ops.SetBackupRetentionTestClock(t, now)

	return &retentionCommandFixture{
		store:   &retentionObjectStore{t: t, bucket: bucket, client: client, stopped: false},
		config:  cfg,
		pool:    pool,
		service: "retention-test-" + uuid.NewString(),
		cutoff:  now.AddDate(0, 0, -14),
	}
}

func (fixture *retentionCommandFixture) run(t *testing.T, execute bool) (string, error) {
	return fixture.runContext(t, t.Context(), execute)
}

func (fixture *retentionCommandFixture) runContext(
	t *testing.T,
	ctx context.Context,
	execute bool,
) (string, error) {
	t.Helper()
	var output bytes.Buffer
	factory := cli.System(fixture.config)
	factory.Out = &output
	factory.SetAuditOutbox(auditadapter.NewTiDBOutbox(fixture.pool))
	factory.SetOperatorIdentitySource(cli.NewOperatorSource(factory))
	registry := clispec.NewRegistry()
	ops.RegisterCommands(registry, factory)
	root := &cobra.Command{Use: "tack", SilenceErrors: true, SilenceUsage: true}
	factory.RegisterGlobalFlags(root)

	for _, command := range clispec.RenderCobra(registry, factory) {
		root.AddCommand(command)
	}

	root.SetOut(&output)
	root.SetErr(&output)
	root.SetContext(ctx)
	arguments := []string{"ops", "backup", "retention", "--operator-service", fixture.service}
	if execute {
		arguments = append(arguments, "--execute")
	}

	root.SetArgs(arguments)
	err := root.Execute()

	return output.String(), err
}

func (fixture *retentionCommandFixture) events(t *testing.T) []audit.Event {
	t.Helper()

	return opsoutbox.Events(
		t,
		fixture.pool,
		opsoutbox.Filter{
			Verb:  audit.VerbOpsBackupRetention,
			Path:  []string{"actor", "id"},
			Value: cli.ServiceActorID(fixture.service).String(),
		},
	)
}
