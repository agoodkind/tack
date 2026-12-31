package datagen

import (
	"context"
	_ "embed"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/adapters/tidb"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/org"
	"goodkind.io/tack/core/service"
)

// openSearchFixtureStores opens FoundationDB stores with search work enabled
// and the ledger org_members repository. The caller runs the returned close
// function after the last fixture write.
func openSearchFixtureStores(ctx context.Context, cfg *config.Config, purpose string) (
	*fdbadapter.Stores,
	org.MemberRepository,
	func(),
	error,
) {
	stores, err := fdbadapter.NewStores(cfg.FDBClusterFile, cfg.FDBTransactionTimeout)
	if err != nil {
		return nil, nil, nil, loggedError(ctx, "qa datagen: open foundationdb for "+purpose, err)
	}
	stores.EnableSearchWork()
	pool, err := tidb.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, nil, loggedError(ctx, "qa datagen: open tidb for "+purpose, err)
	}
	return stores, tidb.NewOrgMemberRepo(pool), func() { _ = pool.Close() }, nil
}

// newSearchFixture stores one included and one excluded definition and one
// node type that lives under the workspace entry node type.
func newSearchFixture(
	ctx context.Context,
	stores *fdbadapter.Stores,
	members org.MemberRepository,
	workspace WorkspaceIdentity,
) (searchFixture, error) {
	return newSearchFixtureWithManifest(ctx, stores, members, workspace, nil)
}

func newSearchFixtureWithManifest(
	ctx context.Context,
	stores *fdbadapter.Stores,
	members org.MemberRepository,
	workspace WorkspaceIdentity,
	manifest *SearchManifest,
) (searchFixture, error) {
	entryID := node.WorkspaceID(workspace.OrgID, workspace.Slug)
	entry, err := stores.Views.Get(ctx, entryID)
	if err != nil || entry == nil {
		return searchFixture{}, loggedError(
			ctx,
			"qa datagen: read search entry node "+entryID.String(),
			errMissing(err),
		)
	}
	nodes, err := service.NewNodeService(
		stores.Nodes,
		stores.Views,
		stores.NodeTypes,
		stores.PropertyDefs,
		stores.Relationships,
		stores.NodeDeleter,
		members,
		stores.Relationships,
	)
	if err != nil {
		return searchFixture{}, loggedError(
			ctx,
			"qa datagen: build the search fixture node service",
			err,
		)
	}
	fixture := searchFixture{
		stores:      stores,
		members:     members,
		nodes:       nodes,
		orgID:       workspace.OrgID,
		entryID:     entryID,
		typeKey:     opaqueKey("n"),
		includedKey: opaqueKey("p"),
		excludedKey: opaqueKey("p"),
		titles:      NewSearchTitles(),
	}
	fixture.titles.Add(SearchItem{Title: workspace.Slug, NodeType: entry.NodeType}, entryID)
	included := searchDefinition(workspace.OrgID, fixture.includedKey, true, 0)
	excluded := searchDefinition(workspace.OrgID, fixture.excludedKey, false, 1)
	for _, definition := range []*node.PropertyDef{included, excluded} {
		if err := stores.PropertyDefs.Set(ctx, definition); err != nil {
			return searchFixture{}, loggedError(
				ctx,
				"qa datagen: store search property "+definition.Name,
				err,
			)
		}
		if manifest != nil {
			manifest.Properties = append(
				manifest.Properties,
				SearchManifestProperty{
					ID:       definition.ID,
					Key:      definition.Name,
					Included: definition.Search.Include,
				},
			)
		}
	}
	var reference node.ReferenceConfig
	kind := &node.Type{
		ID:                 uuid.Must(uuid.NewV7()),
		OrgID:              workspace.OrgID,
		Name:               fixture.typeKey,
		Slug:               fixture.typeKey,
		Color:              "",
		Icon:               "",
		AllowedOps:         nil,
		PropertyDefIDs:     []uuid.UUID{included.ID, excluded.ID},
		PluralSlug:         fixture.typeKey + "s",
		IsBuiltin:          false,
		TypeKey:            fixture.typeKey,
		Features:           nil,
		CanContain:         nil,
		CanLiveUnder:       []string{entry.NodeType},
		Reference:          reference,
		ReferenceTemplates: nil,
		DefaultChildren:    nil,
	}
	if err := stores.NodeTypes.Set(ctx, kind); err != nil {
		return searchFixture{}, loggedError(
			ctx,
			"qa datagen: store search node type "+fixture.typeKey,
			err,
		)
	}
	if manifest != nil {
		manifest.Types = append(manifest.Types, SearchManifestType{ID: kind.ID, Key: kind.TypeKey})
	}
	return fixture, nil
}
