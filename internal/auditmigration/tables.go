// Package auditmigration copies YugabyteDB accounts and audit records to TiDB.
package auditmigration

import "slices"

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

const (
	columnOrganizationID = "org_id"
	columnEventID        = "event_id"
	columnCreatedAt      = "created_at"
	columnUpdatedAt      = "updated_at"
	columnPayload        = "payload"
	columnShard          = "shard"
)

func historicalTables() []copyTable {
	tables := append(accountHistoryTables(), ledgerHistoryTables()...)

	return append(tables, deliveryHistoryTables()...)
}

// The source cursor uses the types of the leading key columns.
func newCopyTable(source, target string, key, fields []copyColumn) copyTable {
	columns := slices.Concat(key, fields)

	return copyTable{source: source, target: target, columns: columns, keys: len(key)}
}
