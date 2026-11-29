package auditmigration

import (
	"strconv"
	"strings"
)

const sourceTimeFormat = `YYYY-MM-DD HH24:MI:SS.US`
const targetTimeFormat = `%Y-%m-%d %H:%i:%s.%f`

func (table copyTable) sourcePage(afterKey bool) string {
	var fields, keys, cursor []string
	for index, column := range table.columns {
		field := `"` + column.name + `"`
		fields = append(fields, sourceField(field, column.kind))
		if index < table.keys {
			keys = append(keys, field)
			cursor = append(cursor, sourceKey("$"+strconv.Itoa(index+1), column.kind))
		}
	}

	query := "SELECT " + strings.Join(fields, ", ") + " FROM " + table.source
	if afterKey {
		query += " WHERE ROW(" + strings.Join(keys, ", ") + ") > ROW(" + strings.Join(cursor, ", ") + ")"
	}
	return query + " ORDER BY " + strings.Join(keys, ", ") + " LIMIT " + strconv.Itoa(copyPageSize)
}

func sourceField(field string, kind columnKind) string {
	switch kind {
	case uuidColumn:
		return "replace(" + field + "::text, '-', '')"
	case blobColumn:
		return "encode(" + field + ", 'hex')"
	case timeColumn:
		return "to_char(" + field + " AT TIME ZONE 'UTC', '" + sourceTimeFormat + "')"
	case boolColumn:
		return "CASE " + field + " WHEN TRUE THEN '1' WHEN FALSE THEN '0' END"
	default:
		return field + "::text"
	}
}

func sourceKey(parameter string, kind columnKind) string {
	switch kind {
	case uuidColumn:
		return "CAST(" + parameter + "::text AS uuid)"
	case timeColumn:
		return "CAST(" + parameter + "::text AS timestamp) AT TIME ZONE 'UTC'"
	case numberColumn:
		return "CAST(" + parameter + "::text AS bigint)"
	default:
		return parameter + "::text"
	}
}

func (table copyTable) targetInsert() string {
	var fields, args []string
	for _, column := range table.columns {
		fields = append(fields, targetIdentifier(column.name))
		args = append(args, targetArgument(column.kind))
	}
	return "INSERT INTO " + table.target + " (" + strings.Join(fields, ", ") + ") VALUES (" + strings.Join(args, ", ") + ")"
}

func (table copyTable) targetVerify() string {
	var fields, where []string
	for index, column := range table.columns {
		field := targetIdentifier(column.name)
		fields = append(fields, targetField(field, column.kind))
		if index < table.keys {
			where = append(where, field+" = "+targetArgument(column.kind))
		}
	}
	return "SELECT " + strings.Join(fields, ", ") + " FROM " + table.target + " WHERE " + strings.Join(where, " AND ")
}

func targetIdentifier(name string) string {
	const backtick = string(rune(96))
	return backtick + name + backtick
}

func targetArgument(kind columnKind) string {
	switch kind {
	case uuidColumn, blobColumn, tokenHashColumn:
		return "UNHEX(?)"
	default:
		return "?"
	}
}

func targetField(field string, kind columnKind) string {
	switch kind {
	case uuidColumn, blobColumn, tokenHashColumn:
		return "LOWER(HEX(" + field + "))"
	case timeColumn:
		return "DATE_FORMAT(" + field + ", '" + targetTimeFormat + "')"
	case boolColumn, numberColumn:
		return "CAST(" + field + " AS CHAR)"
	default:
		return field
	}
}
