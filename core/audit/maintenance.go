package audit

const (
	// VerbOpsInspectRead records a node inspection read.
	VerbOpsInspectRead Verb = "ops.inspect_read"
	// VerbOpsInspectFind records an inspection lookup.
	VerbOpsInspectFind Verb = "ops.inspect_find"
	// VerbOpsInspectQuery records an inspection query.
	VerbOpsInspectQuery Verb = "ops.inspect_query"
	// VerbOpsVerifyNode records a node verification.
	VerbOpsVerifyNode Verb = "ops.verify_node"
	// VerbOpsValidateNode records repair validation.
	VerbOpsValidateNode Verb = "ops.validate_node"
	// VerbOpsRepairClasses records a repair class listing.
	VerbOpsRepairClasses Verb = "ops.repair_classes"
	// VerbOpsRepairPreview records a repair preview.
	VerbOpsRepairPreview Verb = "ops.repair_preview"
	// VerbOpsRepairApply records a repair application.
	VerbOpsRepairApply Verb = "ops.repair_apply"
	// VerbOpsRepairReferenceUniqueness records reference uniqueness repair work.
	VerbOpsRepairReferenceUniqueness Verb = "ops.repair_reference_uniqueness"
	// VerbOpsDatagenSeed records QA data generation.
	VerbOpsDatagenSeed Verb = "ops.datagen_seed"
	// VerbOpsDatagenSoak records QA traffic generation.
	VerbOpsDatagenSoak Verb = "ops.datagen_soak"
	// VerbOpsDatagenSearch records QA verification of public search.
	VerbOpsDatagenSearch Verb = "ops.datagen_search"
	// VerbOpsDatagenRepair records QA node integrity repair checks with
	// ops qa datagen repair and ops.datagen_repair.
	VerbOpsDatagenRepair Verb = "ops.datagen_repair"
	// VerbOpsDatagenLegacyLedgerRow records generation of historical ledger rows
	// without stored outcomes.
	VerbOpsDatagenLegacyLedgerRow Verb = "ops.datagen_legacy_ledger_row"
	// VerbOpsProvision records environment provisioning.
	VerbOpsProvision Verb = "ops.provision"
	// VerbOpsAuditDLQInspect records a dead-letter listing.
	VerbOpsAuditDLQInspect Verb = "ops.audit_dlq_inspect"
	// VerbOpsAuditDLQReplay records dead-letter republication to the audit
	// topic.
	VerbOpsAuditDLQReplay Verb = "ops.audit_dlq_replay"
	// VerbOpsAuditConsumerOffsets records committed consumer lag and outbox
	// remainders.
	VerbOpsAuditConsumerOffsets Verb = "ops.audit_consumer_offsets"
	// VerbOpsSearchAccessRollback records an access policy rollback.
	VerbOpsSearchAccessRollback Verb = "ops.search_access_rollback"
	// VerbOpsAuditSchemaGuardProof records an engine-superuser CREATE TABLE
	// probe against the audit schema, including intent and outcome.
	VerbOpsAuditSchemaGuardProof Verb = "ops.audit_schema_guard_proof"
	// VerbOpsDBBreakGlass records one production SQL statement using the
	// required audited operator command (TACK-327).
	VerbOpsDBBreakGlass Verb = "ops.db_break_glass"
	// VerbOpsAuthTokenCreate records API token creation for an existing user.
	VerbOpsAuthTokenCreate Verb = operatorAuthPrefix + "create"
	// VerbOpsAuthTokenList records a user's API token listing.
	VerbOpsAuthTokenList Verb = operatorAuthPrefix + "list"
	// VerbOpsAuthTokenRevoke records API token revocation.
	VerbOpsAuthTokenRevoke Verb = operatorAuthPrefix + "revoke"
	// VerbOpsActAsCreate records node creation as a specified user (TACK-424).
	VerbOpsActAsCreate Verb = "ops.act_as_create"
	// VerbOpsActAsGrant records the user, org, reason, and grant ID for operator
	// actions as a user. The user's own row includes that grant ID (TACK-424).
	VerbOpsActAsGrant Verb = "ops.act_as_grant"
	// VerbOpsBackfillDefaultChildren records default child backfills.
	VerbOpsBackfillDefaultChildren Verb = "ops.backfill_default_children"
	// VerbOpsBackfillSearchProjections records the one-time explicit metadata
	// rollout.
	VerbOpsBackfillSearchProjections Verb = "ops.backfill_search_projections"
	// VerbOpsBackfillFixedDefinitions records the ops backfill
	// once-fixed-definitions command.
	VerbOpsBackfillFixedDefinitions Verb = "ops.backfill_fixed_definitions"
	// VerbOpsBackfillMetadataNameIndex records the node type-key and
	// property-name index backfill.
	VerbOpsBackfillMetadataNameIndex Verb = "ops.backfill_metadata_name_index"
	// VerbOpsBackfillOrphanNodes records deletion of parentless nodes and
	// descendants.
	VerbOpsBackfillOrphanNodes Verb = "ops.backfill_orphan_nodes"
	// VerbOpsBackfillNodeIntegrity records the frozen-manifest integrity
	// backfill (TACK-582).
	VerbOpsBackfillNodeIntegrity Verb = "ops.backfill_node_integrity"
	// VerbOpsBackfillAuditPartitionNames records renaming audit.events children
	// outside the events_pYYYY_MM_DD format.
	VerbOpsBackfillAuditPartitionNames Verb = "ops.backfill_audit_partition_names"
	// VerbOpsBackfillDropKilltestSchema records the one-time killtest schema
	// deletion.
	VerbOpsBackfillDropKilltestSchema Verb = "ops.backfill_drop_killtest_schema"
	// VerbOpsReindex records property index backfills.
	VerbOpsReindex Verb = "ops.reindex"
	// VerbOpsStrictValidation records strict validation scans and activation.
	VerbOpsStrictValidation Verb = "ops.strict_validation"
	// VerbOpsReferenceDuplicates records duplicate reference reports.
	VerbOpsReferenceDuplicates Verb = "ops.reference_duplicates"
	// VerbOpsBackup records a backup command without a subcommand.
	VerbOpsBackup Verb = "ops.backup"
	// VerbOpsBackupBucketsInit records backup bucket initialization.
	VerbOpsBackupBucketsInit Verb = "ops.backup_buckets_init"
	// VerbOpsBackupYBPITRInit records point-in-time recovery initialization.
	VerbOpsBackupYBPITRInit Verb = "ops.backup_yb_pitr_init"
	// VerbOpsBackupYBSnapshotExport records YugabyteDB snapshot export.
	VerbOpsBackupYBSnapshotExport Verb = "ops.backup_yb_snapshot_export"
	// VerbOpsBackupYBArchiveNode records a per-node YugabyteDB tablet archive.
	VerbOpsBackupYBArchiveNode Verb = "ops.backup_yb_archive_node"
	// VerbOpsBackupRestoreDrill records a backup restore drill.
	VerbOpsBackupRestoreDrill Verb = "ops.backup_restore_drill"
	// VerbOpsBackupFDBContinuousInit records FoundationDB continuous backup
	// setup.
	VerbOpsBackupFDBContinuousInit Verb = "ops.backup_fdb_continuous_init"
	// VerbOpsBackupStalenessCheck records a backup staleness report.
	VerbOpsBackupStalenessCheck Verb = "ops.backup_staleness_check"
	// VerbOpsBackupFDBRestoreVersion records conversion of a time into an FDB
	// restore version.
	VerbOpsBackupFDBRestoreVersion Verb = "ops.backup_fdb_restore_version"
	// VerbOpsDeployVerify records checks of running images against deployed
	// image references.
	VerbOpsDeployVerify Verb = "ops.deploy_verify"
	// VerbOpsSearchProvision records search model, empty index, and alias
	// creation.
	VerbOpsSearchProvision Verb = "ops.search_provision"
	// VerbOpsSearchVerify records search model, mapping, topology, alias, and
	// health checks.
	VerbOpsSearchVerify Verb = "ops.search_verify"
	// VerbOpsSearchSettings records persistent, transient, default, and
	// effective OpenSearch point-in-time limits.
	VerbOpsSearchSettings Verb = "ops.search_settings"
	// VerbOpsSearchAccessRollout records access policy rollout for one
	// permission authority.
	VerbOpsSearchAccessRollout Verb = "ops.search_access_rollout"
	// VerbOpsSearchReindex records search index replacement starts and
	// resumptions.
	VerbOpsSearchReindex Verb = "ops.search_reindex"
	// VerbOpsLedgerNodePrepare records saved master-list alignment before
	// restart (TACK-489).
	VerbOpsLedgerNodePrepare Verb = "ops.ledger_node_prepare"
	// VerbOpsLedgerNodeWait records waiting for restarted-node replication
	// progress (TACK-471).
	VerbOpsLedgerNodeWait Verb = "ops.ledger_node_wait"
	// VerbOpsLedgerAuditBootstrap records migrations and audit role seeding that
	// create the outbox before other operator commands can record.
	VerbOpsLedgerAuditBootstrap Verb = "ops.ledger_audit_bootstrap"
	// VerbOpsLedgerBootstrapWait records waiting for expected masters, tablet
	// servers, and replicas during ledger bootstrap.
	VerbOpsLedgerBootstrapWait Verb = ledgerBootstrapPrefix + "wait"
	// VerbOpsStoreStatus records product-store cluster status reads (TACK-408).
	VerbOpsStoreStatus Verb = "ops.store_status"
	// VerbOpsStoreSetRedundancy records a product-store copy-count change
	// (TACK-408).
	VerbOpsStoreSetRedundancy Verb = "ops.store_set_redundancy"
	// VerbOpsStoreSetCoordinators records coordinator-list changes (TACK-408).
	VerbOpsStoreSetCoordinators Verb = "ops.store_set_coordinators"
	// VerbOpsStoreExclude records process exclusion after data replication
	// (TACK-408).
	VerbOpsStoreExclude Verb = "ops.store_exclude"
	// VerbSearchIndexStructure records index creation, splits, deletion, or
	// alias switches.
	VerbSearchIndexStructure Verb = "search.index_structure"
	// VerbSearchAccessRolloutPhase records a worker step that can change rollout
	// phase.
	VerbSearchAccessRolloutPhase Verb = "search.access_rollout_phase"
	// VerbSearchModelRepair records redeployment of a stuck serving model.
	VerbSearchModelRepair Verb = "search.model_repair"
	// VerbSearchSessionCreate records new search sessions, replays, or visited
	// records.
	VerbSearchSessionCreate Verb = "search.session_create"
	// VerbSearchSessionUpdate records search session record changes.
	VerbSearchSessionUpdate Verb = "search.session_update"
	// VerbSearchSessionDelete records removal of search sessions, replays, or
	// visited records.
	VerbSearchSessionDelete Verb = "search.session_delete"
	// VerbSearchPointInTimeCreate records an OpenSearch point-in-time creation.
	VerbSearchPointInTimeCreate Verb = "search.point_in_time_create"
	// VerbSearchPointInTimeDelete records an OpenSearch point-in-time deletion.
	VerbSearchPointInTimeDelete Verb = "search.point_in_time_delete"
	// VerbAuditPartitionMaintain records one consumer partition maintenance run.
	VerbAuditPartitionMaintain Verb = "audit.partition_maintain"
	// VerbNodeSubtreeDeleteResume records subtree deletion without an active
	// runner.
	VerbNodeSubtreeDeleteResume Verb = "node.subtree_delete_resume"
)
