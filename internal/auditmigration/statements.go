package auditmigration

import "strings"

const (
	sourceTimeFormat = `YYYY-MM-DD HH24:MI:SS.US`
	targetTimeFormat = `%Y-%m-%d %H:%i:%s.%f`
)

func (table copyTable) sourceSelect() string {
	fields := make([]string, 0, len(table.columns))
	for _, column := range table.columns {
		field := `"` + column.name + `"`
		fields = append(fields, sourceField(field, column.kind))
	}

	return "SELECT " + strings.Join(fields, ", ") + " FROM " + table.source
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
	case textColumn, tokenHashColumn, numberColumn, jsonColumn:
	}

	return field + "::text"
}

func (table copyTable) targetInsertBatch(rowCount int) string {
	fields := make([]string, 0, len(table.columns))
	args := make([]string, 0, len(table.columns))

	for _, column := range table.columns {
		fields = append(fields, targetIdentifier(column.name))
		args = append(args, targetArgument(column.kind))
	}

	rowPlaceholder := "(" + strings.Join(args, ", ") + ")"
	rows := repeatPlaceholder(rowPlaceholder, rowCount)

	return "INSERT INTO " + table.target + " (" + strings.Join(
		fields,
		", ",
	) + ") VALUES " + strings.Join(
		rows,
		", ",
	) + " ON DUPLICATE KEY UPDATE " + fields[0] + " = " + fields[0]
}

func (table copyTable) targetVerifyBatch(rowCount int) string {
	fields := make([]string, 0, len(table.columns))
	keyFields := make([]string, 0, table.keys)
	keyArgs := make([]string, 0, table.keys)

	for index, column := range table.columns {
		field := targetIdentifier(column.name)
		fields = append(fields, targetField(field, column.kind))
		if index < table.keys {
			keyFields = append(keyFields, field)
			keyArgs = append(keyArgs, targetArgument(column.kind))
		}
	}

	selectPrefix := "SELECT " + strings.Join(fields, ", ") + " FROM " + table.target + " WHERE "
	if table.keys == 1 {
		placeholders := repeatPlaceholder(keyArgs[0], rowCount)

		return selectPrefix + keyFields[0] + " IN (" + strings.Join(placeholders, ", ") + ")"
	}

	keyTuple := "(" + strings.Join(keyArgs, ", ") + ")"
	tuples := repeatPlaceholder(keyTuple, rowCount)

	return selectPrefix + "(" + strings.Join(keyFields, ", ") + ") IN (" + strings.Join(
		tuples,
		", ",
	) + ")"
}

func repeatPlaceholder(placeholder string, count int) []string {
	values := make([]string, count)
	for index := range values {
		values[index] = placeholder
	}

	return values
}

func targetIdentifier(name string) string {
	const backtick = "`"

	return backtick + name + backtick
}

func targetArgument(kind columnKind) string {
	switch kind {
	case uuidColumn, blobColumn, tokenHashColumn:
		return "UNHEX(?)"
	case textColumn, timeColumn, boolColumn, numberColumn, jsonColumn:
	}

	return "?"
}

func targetField(field string, kind columnKind) string {
	switch kind {
	case uuidColumn, blobColumn, tokenHashColumn:
		return "LOWER(HEX(" + field + "))"
	case timeColumn:
		return "DATE_FORMAT(" + field + ", '" + targetTimeFormat + "')"
	case boolColumn, numberColumn:
		return "CAST(" + field + " AS CHAR)"
	case textColumn, jsonColumn:
	}

	return field
}
