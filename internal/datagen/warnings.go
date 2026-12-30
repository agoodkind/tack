package datagen

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// warningSearchOrder places the warning property after the included and excluded properties.
const warningSearchOrder = 2

// warningPhrases stores the warning node name and the valid and invalid text from the fixture JSON.
type warningPhrases struct {
	Name    string `json:"name"`
	Valid   string `json:"valid"`
	Invalid string `json:"invalid"`
}

// SearchWarningCase reports the verified warning for a node value with an inapplicable
// property. The verification deletes the node after it verifies the warning.
type SearchWarningCase struct {
	NodeID        uuid.UUID `json:"node_id"`
	PropertyName  string    `json:"property_name"`
	PropertyDefID uuid.UUID `json:"property_def_id"`
	Reason        string    `json:"reason"`
	Revision      string    `json:"revision"`
}

// verifyPropertyWarning makes a stored property inapplicable and checks that the serving
// index omits its text and FoundationDB lists its warning. It also checks that tack_search
// returns the node for its name and valid property text. It then deletes the node, which
// strict validation rejects while it stores the inapplicable property, and returns the
// warning case. When a check fails, it still deletes the node and returns both errors.
func (r searchRun) verifyPropertyWarning(ctx context.Context) (SearchWarningCase, error) {
	phrases := r.phrases.Warning
	definition := searchDefinition(r.fixture.orgID, opaqueKey("p"), true, warningSearchOrder)
	if err := r.fixture.stores.PropertyDefs.Set(ctx, definition); err != nil {
		return SearchWarningCase{}, loggedError(
			ctx,
			"qa datagen: store warning property "+definition.Name,
			err,
		)
	}
	nodeID, err := r.fixture.putProps(
		ctx,
		phrases.Name,
		map[string]json.RawMessage{
			r.fixture.includedKey: json.RawMessage(strconv.Quote(phrases.Valid)),
			definition.Name:       json.RawMessage(strconv.Quote(phrases.Invalid)),
		},
	)
	if err != nil {
		return SearchWarningCase{}, err
	}
	warningCase, err := r.observeWarning(ctx, nodeID, definition)
	if err != nil {
		joined := errors.Join(err, r.fixture.remove(ctx, nodeID))
		return SearchWarningCase{}, loggedError(
			ctx,
			"qa datagen: verify the warning of node "+nodeID.String(),
			joined,
		)
	}
	if err := r.removeWarningNode(ctx, nodeID); err != nil {
		return SearchWarningCase{}, err
	}
	return warningCase, nil
}

// observeWarning restricts the definition to a feature that the node type lacks and checks
// the serving index, the warning listing, and the node's remaining search text.
func (r searchRun) observeWarning(
	ctx context.Context,
	nodeID uuid.UUID,
	definition *node.PropertyDef,
) (SearchWarningCase, error) {
	phrases := r.phrases.Warning
	if err := r.eventually(
		ctx,
		"find property text before restricting the property to a feature",
		func(ctx context.Context) error {
			return r.includes(ctx, phrases.Invalid, nodeID)
		},
	); err != nil {
		return SearchWarningCase{}, err
	}
	narrowed := *definition
	narrowed.AppliesToFeatures = []string{opaqueKey("f")}
	if err := r.fixture.stores.PropertyDefs.Set(ctx, &narrowed); err != nil {
		return SearchWarningCase{}, loggedError(
			ctx,
			"qa datagen: restrict applicability of warning property "+definition.Name,
			err,
		)
	}
	var listed node.PropertyDiagnostic
	if err := r.eventually(
		ctx,
		"exclude inapplicable property text from the serving index and list its warning",
		func(ctx context.Context) error {
			if err := r.notIndexed(ctx, phrases.Invalid, nodeID); err != nil {
				return err
			}
			warning, err := r.listedWarning(ctx, nodeID, definition)
			listed = warning
			return err
		},
	); err != nil {
		return SearchWarningCase{}, err
	}
	checks := []struct {
		description string
		query       string
	}{
		{"find warning node by name", phrases.Name},
		{"find warning node by its valid property text", phrases.Valid},
	}
	for _, step := range checks {
		if err := r.eventually(
			ctx,
			step.description,
			func(ctx context.Context) error {
				return r.includes(ctx, step.query, nodeID)
			},
		); err != nil {
			return SearchWarningCase{}, err
		}
	}
	slog.InfoContext(
		ctx,
		"qa.datagen.search_warning_verified",
		slog.String("node_id", nodeID.String()),
		slog.String("property_name", definition.Name),
		slog.String("reason", string(listed.Reason)),
	)
	return SearchWarningCase{
		NodeID:        nodeID,
		PropertyName:  listed.PropertyName,
		PropertyDefID: listed.PropertyDefID,
		Reason:        string(listed.Reason),
		Revision:      listed.Revision,
	}, nil
}
