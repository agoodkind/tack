// Package auditmigration copies quiesced YugabyteDB accounts and audit records to TiDB.
package auditmigration

import "strings"

type columnKind uint8

const (
	textColumn columnKind = iota
	uuidColumn
	blobColumn
	tokenHashColumn
	timeColumn
	boolColumn
	numberColumn
	jsonColumn
)

type copyColumn struct {
	name string
	kind columnKind
}

type copyTable struct {
	source  string
	target  string
	columns []copyColumn
	keys    int
}

// The key columns come first. The source cursor uses the original column
// types, even when the projection converts a value for the target.
func historicalTables() []copyTable {
	return []copyTable{
		{"public.users", "tack.users", columns(
			"id:uuid email display_name avatar_url is_active:bool created_at:time updated_at:time"), 1},
		{"public.api_tokens", "tack.api_tokens", columns(
			"id:uuid user_id:uuid token_hash:token label last_used:time expires_at:time created_at:time"), 1},
		{"public.org_members", "tack.org_members", columns(
			"id:uuid org_id:uuid user_id:uuid role:number created_at:time"), 1},
		{"audit.pii", "audit.pii", columns(
			"pii_ref:uuid payload:blob redacted:bool redacted_at:time subject_id:uuid org_id:uuid"), 1},
		{"audit.events", "audit.events", columns(
			"org_id:uuid shard:number event_time:time seq:number event_id:uuid actor_id:uuid actor_kind:number " +
				"action outcome entity_kind entity_id:uuid context:json delta:json pii_ref:uuid " +
				"prev_hash:blob row_hash:blob error:json extra:json hash_version:number idempotency_key"), 5},
		{"audit.event_parts", "audit.event_parts", columns(
			"org_id:uuid event_id:uuid part_index:number digest payload:blob"), 3},
		{"audit.notarizations", "audit.notarizations", columns(
			"org_id:uuid notarized_at:time merkle_root:blob shard_heads:json signature:blob signing_key signing_host"), 2},
		{"audit.chain_heads", "audit.chain_heads", columns(
			"org_id:uuid shard:number last_seq:number last_hash:blob updated_at:time"), 2},
		{"audit.projected_events", "audit.projected_events", columns("event_id:uuid projected_at:time"), 1},
		{"audit.consumer_offsets", "audit.consumer_offsets", columns(
			"consumer_group topic partition:number offset:number updated_at:time"), 3},
		{"audit.events_dlq", "audit.events_dlq", columns(
			"topic partition:number offset:number received_at:time payload:blob error attempt_count:number last_attempt_at:time"), 3},
		{"audit.completed_transports", "audit.completed_transports", columns(
			"event_id:uuid transport_digest completed_at:time"), 1},
	}
}

func columns(spec string) []copyColumn {
	kinds := map[string]columnKind{
		"": textColumn, "uuid": uuidColumn, "blob": blobColumn, "token": tokenHashColumn,
		"time": timeColumn, "bool": boolColumn, "number": numberColumn, "json": jsonColumn,
	}
	columns := make([]copyColumn, 0)
	for _, field := range strings.Fields(spec) {
		name, typeName, _ := strings.Cut(field, ":")
		kind, known := kinds[typeName]
		if !known {
			panic("unknown audit migration column kind " + typeName)
		}
		columns = append(columns, copyColumn{name: name, kind: kind})
	}
	return columns
}
