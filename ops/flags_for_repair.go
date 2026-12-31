package ops

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/domain/node"
)

const (
	repairNodeIDEnv       = "TACK_REPAIR_NODE_ID"
	repairFindModeEnv     = "TACK_REPAIR_FIND_MODE"
	repairFindNodeTypeEnv = "TACK_REPAIR_FIND_NODE_TYPE"
	repairFindAddressEnv  = "TACK_REPAIR_FIND_ADDRESS"
	repairFindPropEnv     = "TACK_REPAIR_FIND_PROPERTY"
	repairFindValueEnv    = "TACK_REPAIR_FIND_VALUE_JSON"
	repairFindOrgIDEnv    = "TACK_REPAIR_FIND_ORG_ID"
)

type repairSelectedNode struct {
	NodeID             uuid.UUID     `json:"node_id"`
	Resolve            *node.Resolve `json:"resolve,omitempty"`
	Node               *node.Node    `json:"node,omitempty"`
	NodeView           *node.View    `json:"node_view,omitempty"`
	NodeInstanceCount  int           `json:"node_instance_count"`
	NodeViewCount      int           `json:"node_view_count"`
	PropertyIndexCount int           `json:"property_index_count"`
	OutgoingRelCount   int           `json:"outgoing_relationship_count"`
	IncomingRelCount   int           `json:"incoming_relationship_count"`
	Warnings           []string      `json:"warnings,omitempty"`
}

type repairFindResult struct {
	Mode         string                            `json:"mode"`
	Input        map[string]string                 `json:"input"`
	Matches      []repairSelectedNode              `json:"matches,omitempty"`
	Inspections  []fdbadapter.NodeInspectionReport `json:"inspections,omitempty"`
	RemovalGates []string                          `json:"removal_gates,omitempty"`
	Warnings     []string                          `json:"warnings,omitempty"`
}

type repairQueryResult struct {
	NodeID                uuid.UUID                        `json:"node_id"`
	Selection             *repairSelectedNode              `json:"selection,omitempty"`
	Raw                   *fdbadapter.NodeInspectionReport `json:"raw,omitempty"`
	IndexedPropertyChecks []repairIndexedPropertyCheck     `json:"indexed_property_checks,omitempty"`
	Warnings              []string                         `json:"warnings,omitempty"`
}

type repairIndexedPropertyCheck struct {
	PropertyName     string `json:"property_name"`
	ExpectedFromNode bool   `json:"expected_from_node"`
	MatchingRowCount int    `json:"matching_row_count"`
}

func readRequiredUUIDEnv(name string) (uuid.UUID, error) {
	value, ok := os.LookupEnv(name)
	if !ok || value == "" {
		return uuid.Nil, &opsError{message: name + " is required"}
	}

	identifier, err := uuid.Parse(value)
	if err != nil {
		slog.Error("repair.uuid_invalid", slog.String("variable", name), slog.Any("err", err))

		return uuid.Nil, fmt.Errorf("parse %s %q: %w", name, value, err)
	}

	return identifier, nil
}

func readRequiredStringEnv(name string) (string, error) {
	value, ok := os.LookupEnv(name)
	if !ok || value == "" {
		return "", &opsError{message: name + " is required"}
	}

	return value, nil
}

func readRequiredJSONEnv(name string) (json.RawMessage, error) {
	value, err := readRequiredStringEnv(name)
	if err != nil {
		return nil, err
	}

	raw := json.RawMessage(value)
	if !json.Valid(raw) {
		return nil, &opsError{message: name + " must contain valid JSON"}
	}

	return raw, nil
}

func readRepairAddressEnv() (string, error) {
	return readRequiredStringEnv(repairFindAddressEnv)
}

func writeRepairOutput[Output *repairSelectedNode | *repairQueryResult | *repairFindResult](
	value Output,
) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		slog.Error("repair.output_failed", slog.Any("err", err))

		return fmt.Errorf("encode repair output: %w", err)
	}

	return nil
}
