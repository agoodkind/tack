# Tack workload chart

The chart deploys the Tack server and audit consumer. Both workloads use
`kafkaBootstrap` and `auditTopic` to connect to the same audit queue. The consumer
uses its existing consumer group by default. Set `consumer.settings.AUDIT_CONSUMER_GROUP_ID`
to the deployed group when adopting an environment that uses another group.

Supply the image references as `repository@sha256:digest`, set `environment`,
and select the ConfigMap that publishes the FoundationDB cluster file. Each
pod copies the cluster file to a writable volume. The FoundationDB client
can update its local copy when coordinators change.

Set `app.identity` and `migrations.identity` to the service principals that
record these operations. Put nonsecret environment settings in `settings`
or in the corresponding workload's settings. Supply Secret names through
the chart values and create the Secrets in the release namespace.

The chart defaults to YugabyteDB. In Helmfile settings, enable `tidb.enabled`
to deploy TiDB. Set `tack.sqlBackend: tidb` when Tack should use that cluster.
Use MySQL connection strings for TiDB and PostgreSQL connection strings for
YugabyteDB.

| Value | YugabyteDB keys | TiDB keys |
| --- | --- | --- |
| `app.secret` | `DATABASE_URL`, `AUDIT_OPERATOR_DSN` | `DATABASE_URL` |
| `consumer.secret` | `AUDIT_CONSUMER_YUGABYTE_DSN`, `audit-signing.pem` | `AUDIT_CONSUMER_TIDB_WRITER_DSN`, `AUDIT_CONSUMER_TIDB_PUBLISHER_DSN`, `audit-signing.pem` |
| `migrations.secret` | `DATABASE_URL` for the migration principal, `AUDIT_OPERATOR_DSN` | `DATABASE_URL` for the migration principal |
| `migrations.seedSecret` | `DATABASE_URL` for the seed principal, `AUDIT_OPERATOR_DSN`, `SEED_API_TOKEN` | `DATABASE_URL` for the seed principal, `SEED_API_TOKEN` |

When OpenSearch is enabled, include `OPENSEARCH_PASSWORD`, `OPENSEARCH_CURSOR_KEY`,
and `search-ca.crt` in `app.secret`.

Run the schema migration in a separate release with `workloadsEnabled: false`
and `migrationsEnabled: true`. Wait for that release to succeed before deploying
the app or audit consumer. For TiDB, provision the login accounts and their
role assignments separately. Leave `migrations.initializeRoles` false.

For YugabyteDB role initialization, set `migrations.initializeRoles` and supply
`migrations.roleSecret` with `DATABASE_URL` for role initialization,
`AUDIT_OPERATOR_DSN`, `AUDIT_WRITER_PASSWORD`, `AUDIT_READER_PASSWORD`,
`AUDIT_REDACTOR_PASSWORD`, `AUDIT_OPERATOR_PASSWORD`, `TACK_APP_PASSWORD`,
and `TACK_MIGRATOR_PASSWORD`.

To initialize empty product storage, enable `migrations.seed` and set
`SEED_EMAIL` and `SEED_NAME` in `migrations.seedSettings`. Disable the seed Job
in the settings after the initial deployment succeeds. The seed command
refuses to run against a FoundationDB cluster that already contains an org.
