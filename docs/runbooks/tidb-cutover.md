# Cut over the Tack audit ledger to TiDB

Rehearse the cutover in QA before selecting TiDB for production. The import
keeps existing audit rows, redactions, signatures, chain heads, and Kafka
delivery positions. It enables FoundationDB revisions after verifying the
imported chains.

1. Select the attested Tack bundle in Configs. Enable the TiDB chart and keep
   Tack on YugabyteDB. Check that PD and TiKV have healthy replicas in three
   separate fault domains. Check that the TiDB Service and its endpoints
   use IPv6.
2. Run snapshot and point in time restores in a separate TiDB cluster. Record
   the snapshot time, log checkpoint, requested recovery time, and elapsed
   restore time. Test records on both sides of the requested recovery time.
   Test the restored login grants and verify the restored audit chains.
3. Set `TACK_SQL_BACKEND=tidb` and supply the TiDB migration connection through
   `DATABASE_URL_FILE`. Give the migration Job access to FoundationDB. Run
   `tack-ops migrate --execute`. Tack records a migration attempt in
   FoundationDB before applying schema changes to TiDB.
4. Create separate TiDB logins for the application, publisher, ledger writer,
   reader, and redactor. Grant each login its matching role and set that role
   as the default. Verify the app can insert a pending event. Verify TiDB
   refuses attempts by the app to update the event or write a ledger row.
5. Stop application and operator writes. Drain the FoundationDB and
   YugabyteDB outboxes through Kafka. Compare each Kafka partition's high
   watermark with its committed delivery position. Stop all YugabyteDB audit
   consumers after they finish recording those positions.
6. Supply the read only YugabyteDB connection through
   `TACK_TIDB_CUTOVER_SOURCE_DSN_FILE`. Run
   `tack-ops ops backfill once-tidb-ledger` with flags that identify who runs this import.
   Review the source and destination row counts. Run the same command
   with `--execute` to copy and verify the rows. Keep writers stopped while
   retrying an interrupted import.
7. Select TiDB for the Tack workloads in Configs. Verify the audit consumer
   starts from the imported database positions. Exercise a new write in QA.
   Verify the appended row uses the imported shard head and check the
   corresponding FoundationDB revision. Check login and token revocation
   behavior before opening traffic.

Retain the frozen YugabyteDB source until the recovery drill and cutover
checks pass. Starting the old writers after TiDB accepts writes would split
the ledger history.

## Restore TiDB in isolation

1. Use the TiDB chart to create a separate release and set `restore.name`,
   `restore.sourceCluster`, and `restore.snapshotPrefix`. Supply the same
   SeaweedFS bucket and a Secret for backup access. Keep the recovery release
   isolated from the live producers and consumers.
2. For a point in time restore, also set `restore.logPrefix` and
   `restore.restoredAt`. Use the snapshot and logs reported by TiDB Operator.
   The log checkpoint must include the requested time.
3. Wait for the operator to report the restore result. Compare row counts,
   chain heads, signatures, and login grants with the evidence for the
   selected recovery time. Confirm the restored database excludes a record
   created after that time.
4. Confirm Kafka can deliver events from the restored database's saved
   positions. Verify repeat delivery leaves one copy of each event and the
   next append continues the restored hash chain.
