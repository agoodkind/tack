# Configure FoundationDB cluster resources

Install the upstream FoundationDB operator and its resource definitions before this chart.
The chart requires explicit redundancy, storage, and process resource settings.

1. Set `engine.version` to `7.4.6` or `7.4.7` to match the existing database version. The default is `7.4.6`.
2. Set `redundancyMode` to `single` for disposable QA. Set the production mode from the verified existing database configuration. The chart also accepts `double` and `triple`.
3. Set `storage.class` to a StorageClass with `Retain` reclamation and set `storage.size` for each stateful process.
4. Set `resources.requests.cpu` and `resources.requests.memory` for each process. Supply `processCounts` when overriding the operator's process allocation.
5. Provide enough worker fault domains. The operator requests one coordinator for `single`, three for `double`, and five for `triple`. It assigns distinct hostname fault domains to coordinators. Triple mode therefore requires at least five eligible workers. [Upstream fault domains](https://github.com/FoundationDB/fdb-kubernetes-operator/blob/v2.36.0/docs/manual/fault_domains.md)
6. Configure clients to import `cluster-file` from the operator-created ConfigMap `<Helm release name>-config`. Copy the file into a writable volume before starting a long-running client. [Upstream client setup](https://github.com/FoundationDB/fdb-kubernetes-operator/blob/v2.36.0/docs/manual/getting_started.md#accessing-a-cluster)

Validate pure IPv6 reconciliation, database readiness, and volume reattachment on QA before production. The chart selects IPv6 explicitly and uses Kubernetes node names as FoundationDB fault domains. The operator creates the database pods, persistent volume claims, Services, and cluster-file ConfigMap.

## Enable continuous backups

Complete a QA restore before enabling production backups. Keep `backup.enabled` false until that check passes. To prepare backup agents for the QA restore without starting a backup, enable the resource with `backup.state` set to `Stopped`.

1. Set `backup.blobStoreConfiguration.accountName` to the native account and endpoint, such as `account@object-store.example:443`. Set `bucket` and `backupName` within that mapping to the backup destination.
2. Store the native FoundationDB blobstore credentials file in an existing Kubernetes Secret. Set `backup.credentials.secretName` and `backup.credentials.key` to that Secret and file key. The backup agents read the mounted file through `FDB_BLOB_CREDENTIALS`.
3. For HTTPS object storage, set `backup.tls.secretName` to an existing Secret containing a parseable certificate, private key, and CA file. Set its key mappings when they differ from the chart defaults. For an explicitly selected HTTP endpoint, add `secure_connection=0` to `backup.blobStoreConfiguration.urlParameters`.
4. Configure the operator deployment to mount the credentials and TLS files and set the same FoundationDB environment variables. The operator runs the backup management commands and needs its own object store access. Follow the [upstream backup instructions](https://github.com/FoundationDB/fdb-kubernetes-operator/blob/v2.36.0/docs/manual/backup.md#configuring-the-operator).
5. Set `backup.agentCount`, `backup.snapshotPeriodSeconds`, and `backup.resources.requests` for the backup agents. Set `backup.nodeSelector` and `backup.tolerations` when the agents require specific workers.
6. Set `backup.enabled` to true and `backup.state` to `Running` to start continuous backups. Use `Paused` to pause backup agents or `Stopped` to stop the backup while retaining agents for restoration.

Deleting the backup resource stops its backup and retains stored backup data.

## Configure backup retention

Keep `retention.enabled` false and `retention.suspend` true until the restore pipeline suspends expiration, waits for active expiration Jobs to finish, and resumes expiration only after restoration finishes. Kubernetes `concurrencyPolicy: Forbid` prevents overlapping Jobs from this CronJob; it does not exclude restores.

1. Set `retention.backupURL` to the complete native destination from `FoundationDBBackup.status.backupDetails.url`, including the bucket query parameter. Keep credentials in the backup Secret.
2. Set `retention.deleteBeforeDays` and `retention.minRestorableDays` to the required retention windows. FoundationDB measures both windows backward from the latest backup log version. They do not measure time from the current clock. The native expiration command rejects deletion that violates minimum restorability. [FoundationDB expiration options](https://github.com/apple/foundationdb/blob/7.4.6/fdbbackup/backup.actor.cpp#L1059-L1100)
3. Set `retention.schedule` to a cron expression in UTC and set `retention.resources.requests` for the expiration Job.
4. After implementing and validating restore exclusion on QA, set `retention.enabled` to true. Review the suspended CronJob before setting `retention.suspend` to false.

The CronJob runs `/usr/bin/fdbbackup expire` directly with the selected engine image and the backup Secret mounts. It never supplies `--force`. The chart does not schedule restore drills.
