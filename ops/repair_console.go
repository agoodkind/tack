package ops

import (
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/org"
	"goodkind.io/tack/core/service"
)

// RepairClass identifies one concrete repair strategy.
type RepairClass string

const (
	// RepairClassReferenceProperty repairs a UUID reference property from
	// generic source fields.
	RepairClassReferenceProperty RepairClass = "reference_property"
	// RepairClassParentReference repairs a node's generic parent reference
	// from source fields.
	RepairClassParentReference RepairClass = "parent_reference"
	// RepairClassPropsTransform applies generic property delete, rename,
	// and append transforms.
	RepairClassPropsTransform RepairClass = "props_transform"
)

// RepairPreviewInput selects one node and repair class for planning.
type RepairPreviewInput struct {
	Class   RepairClass
	NodeID  uuid.UUID
	Profile *RepairReferenceProfile
}

// RepairApplyInput confirms and applies one previously previewed repair.
type RepairApplyInput struct {
	ActorID           uuid.UUID
	Class             RepairClass
	ConfirmationToken string
	NodeID            uuid.UUID
	Profile           *RepairReferenceProfile
}

// RepairApplyResult returns the applied write plus the preview it matched.
type RepairApplyResult struct {
	Applied bool           `json:"applied"`
	Preview *RepairPreview `json:"preview"`
	View    *node.View     `json:"view,omitempty"`
}

// RepairConsole previews and applies node repair mutations.
type RepairConsole struct {
	nodeTypes     node.TypeRepository
	propertyDefs  node.PropertyDefRepository
	reader        node.Reader
	updater       *service.NodeService
	relationships node.RelationshipRepository
}

// NewRepairConsole builds the repair core over generic node repositories.
//
// The console uses the supplied repositories to plan and apply repairs.
//
//	&RepairConsole{}
func NewRepairConsole(
	nodes node.MutableNodeRepository,
	reader node.Reader,
	nodeTypes node.TypeRepository,
	propertyDefs node.PropertyDefRepository,
	members org.MemberRepository,
	memberTargets node.MemberTargetAdder,
	relationships ...node.RelationshipRepository,
) (*RepairConsole, error) {
	var relationshipRepo node.RelationshipRepository
	if len(relationships) > 0 {
		relationshipRepo = relationships[0]
	}

	updater, err := service.NewNodeService(
		nodes,
		reader,
		nodeTypes,
		propertyDefs,
		relationshipRepo,
		nil,
		members,
		memberTargets,
	)
	if err != nil {
		slog.Error("repair.console_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("build the repair console: %w", err)
	}

	return &RepairConsole{
		nodeTypes:     nodeTypes,
		propertyDefs:  propertyDefs,
		reader:        reader,
		updater:       updater,
		relationships: relationshipRepo,
	}, nil
}

// NewRepairConsoleFromEnv builds the repair core from the shared ops env.
//
// The environment supplies the stores that the repair console needs.
//
//	&Env{}
func NewRepairConsoleFromEnv(env *Env) (*RepairConsole, error) {
	return NewRepairConsole(
		env.Stores.Nodes,
		env.Stores.Views,
		env.Stores.NodeTypes,
		env.Stores.PropertyDefs,
		env.sqlRepos().members,
		env.Stores.Relationships,
		env.Stores.Relationships,
	)
}
