package foundationdb

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func queryNodeInstances(
	transaction fdb.ReadTransaction,
	nodeID uuid.UUID,
) ([]InspectNodeInstance, error) {
	return queryNodeRows(
		transaction,
		nodeID,
		keyNodeInstance,
		func(orgID uuid.UUID, nodeType string, value *node.Node) InspectNodeInstance {
			return InspectNodeInstance{
				OrgID:    orgID,
				NodeType: nodeType,
				NodeID:   nodeID,
				Value:    value,
			}
		},
	)
}

func queryNodeViews(transaction fdb.ReadTransaction, nodeID uuid.UUID) ([]InspectNodeView, error) {
	return queryNodeRows(
		transaction,
		nodeID,
		keyNodeView,
		func(orgID uuid.UUID, nodeType string, value *node.View) InspectNodeView {
			return InspectNodeView{OrgID: orgID, NodeType: nodeType, NodeID: nodeID, Value: value}
		},
	)
}

func queryNodeRows[Value node.Node | node.View, Row InspectNodeInstance | InspectNodeView](
	transaction fdb.ReadTransaction,
	nodeID uuid.UUID,
	family string,
	row func(uuid.UUID, string, *Value) Row,
) ([]Row, error) {
	entries, err := scanPrefix(transaction, family)
	if err != nil {
		return nil, err
	}

	rows := make([]Row, 0)

	for _, entry := range entries {
		fields, err := tuple.Unpack(stripPrefix(entry.Key))
		if err != nil || len(fields) != inspectionNodeFields {
			continue
		}

		identifier, err := uuid.Parse(asString(fields, inspectedIDIndex))
		if err != nil || identifier != nodeID {
			continue
		}

		var stored Value
		if err := json.Unmarshal(entry.Value, &stored); err != nil {
			wrapped := fmt.Errorf("unmarshal %s for %s: %w", family, nodeID, err)
			slog.Error("foundationdb.query_node_rows_failed", slog.Any("err", wrapped))

			return nil, wrapped
		}

		rows = append(
			rows,
			row(parseUUID(fields, 1), asString(fields, inspectedTypeIndex), &stored),
		)
	}

	return rows, nil
}

func queryPropertyRows(
	tr fdb.ReadTransaction,
	nodeID uuid.UUID,
) ([]InspectPropertyIndexRow, error) {
	kvs, err := scanPrefix(tr, keyNodeByProperty)
	if err != nil {
		return nil, err
	}

	out := make([]InspectPropertyIndexRow, 0)

	for _, kv := range kvs {
		fields, err := tuple.Unpack(stripPrefix(kv.Key))
		if err != nil || len(fields) != inspectionPropertyFields {
			continue
		}

		rowNodeID, err := uuid.Parse(asString(fields, propertyNodeIndex))
		if err != nil || rowNodeID != nodeID {
			continue
		}

		out = append(
			out,
			InspectPropertyIndexRow{
				OrgID:        parseUUID(fields, 1),
				NodeType:     asString(fields, inspectedTypeIndex),
				PropertyName: asString(fields, propertyNameIndex),
				EncodedValue: encodedValueBytes(fields, propertyValueIndex),
				NodeID:       rowNodeID,
			},
		)
	}

	return out, nil
}
