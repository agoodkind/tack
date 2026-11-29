package auditmigration

func ledgerHistoryTables() []copyTable {
	return []copyTable{
		newCopyTable(
			"audit.pii",
			"audit.pii",
			[]copyColumn{
				{"pii_ref", uuidColumn},
			},
			[]copyColumn{
				{columnPayload, blobColumn},
				{"redacted", boolColumn},
				{"redacted_at", timeColumn},
				{"subject_id", uuidColumn},
				{columnOrganizationID, uuidColumn},
			},
		),
		newCopyTable(
			"audit.events",
			"audit.events",
			[]copyColumn{
				{columnOrganizationID, uuidColumn},
				{columnShard, numberColumn},
				{"event_time", timeColumn},
				{"seq", numberColumn},
				{columnEventID, uuidColumn},
			},
			[]copyColumn{
				{"actor_id", uuidColumn},
				{"actor_kind", numberColumn},
				{"action", textColumn},
				{"outcome", textColumn},
				{"entity_kind", textColumn},
				{"entity_id", uuidColumn},
				{"context", jsonColumn},
				{"delta", jsonColumn},
				{"pii_ref", uuidColumn},
				{"prev_hash", blobColumn},
				{"row_hash", blobColumn},
				{"error", jsonColumn},
				{"extra", jsonColumn},
				{"hash_version", numberColumn},
				{"idempotency_key", textColumn},
			},
		),
		newCopyTable(
			"audit.event_parts",
			"audit.event_parts",
			[]copyColumn{
				{columnOrganizationID, uuidColumn},
				{columnEventID, uuidColumn},
				{"part_index", numberColumn},
			},
			[]copyColumn{
				{"digest", textColumn},
				{columnPayload, blobColumn},
			},
		),
		newCopyTable(
			"audit.notarizations",
			"audit.notarizations",
			[]copyColumn{
				{columnOrganizationID, uuidColumn},
				{"notarized_at", timeColumn},
			},
			[]copyColumn{
				{"merkle_root", blobColumn},
				{"shard_heads", jsonColumn},
				{"signature", blobColumn},
				{"signing_key", textColumn},
				{"signing_host", textColumn},
			},
		),
		newCopyTable(
			"audit.chain_heads",
			"audit.chain_heads",
			[]copyColumn{
				{columnOrganizationID, uuidColumn},
				{columnShard, numberColumn},
			},
			[]copyColumn{
				{"last_seq", numberColumn},
				{"last_hash", blobColumn},
				{columnUpdatedAt, timeColumn},
			},
		),
	}
}
