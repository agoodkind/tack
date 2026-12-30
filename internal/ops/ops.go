// Package ops registers and runs maintenance operations against Tack stores.
// The CLI selects operations by lowercase, dot-separated names such as
// reindex and backfill.default_children. Run initializes shared
// configuration, a TiDB pool, and FDB stores before execution, then
// closes the environment.
package ops

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sort"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/clispec"
)

// Operation defines a maintenance operation. The framework initializes Env
// before calling Run and closes it afterward.
type Operation struct {
	Name        string
	Lifetime    clispec.Lifetime
	Audit       audit.Spec
	Description string
	Run         func(ctx context.Context, env *Env) error
	// DryRun reports the work that Run would perform without writing state.
	// The batch command calls DryRun when the operator omits --execute.
	DryRun func(ctx context.Context, env *Env) error //exhaustruct:optional
}

// Env provides shared dependencies for an operation. NewEnv opens Stores and
// the TiDB SQL pool; Env.Close releases the open SQL pool after execution.
type Env struct {
	Cfg    *config.Config
	TiDB   *sql.DB
	Stores *fdbadapter.Stores
	Log    *slog.Logger
}

// NewEnv opens the TiDB SQL pool and FDB stores for op use.
//
// Callers must Close the returned env.
//
//	&Env{}
func NewEnv(ctx context.Context, cfg *config.Config) (*Env, error) {
	tidbPool, err := openEnvSQL(ctx, cfg)
	if err != nil {
		return nil, err
	}

	stores, err := fdbadapter.NewStores(cfg.FDBClusterFile, cfg.FDBTransactionTimeout)
	if err != nil {
		closeEnvSQL(tidbPool)
		slog.ErrorContext(ctx, "ops.stores_failed", slog.Any("err", err))

		return nil, fmt.Errorf("foundationdb: %w", err)
	}

	if cfg.SearchEndpoint != "" {
		stores.EnableSearchWork()
	}

	return &Env{
		Cfg:    cfg,
		TiDB:   tidbPool,
		Stores: stores,
		Log:    slog.Default(),
	}, nil
}

// Close releases the open SQL pool.
//
// The FDB bindings do not provide a per-process close.
//
//	nil
func (e *Env) Close() {
	if e == nil {
		return
	}

	closeEnvSQL(e.TiDB)
}

var registry = map[string]func(string) Operation{
	"backfill.default_children":   backfillDefaultChildrenOperation,
	"reference.duplicates":        referenceDuplicatesOperation,
	"reindex":                     reindexOperation,
	"repair.find":                 repairFindOperation,
	"repair.query":                repairQueryOperation,
	"repair.read":                 repairReadOperation,
	"repair.reference_uniqueness": repairReferenceUniquenessOperation,
	"repair.sequence_scope_ids":   repairSequenceScopeIDsOperation,
}

// Get returns the op registered under name.
//
// The second result reports whether the registry contains the name.
//
//	"repair.read"
func Get(name string) (Operation, bool) {
	create, ok := registry[name]
	if !ok {
		var missing Operation

		return missing, false
	}

	return create(name), true
}

// List returns every registered op, sorted by name.
//
// Each call creates a fresh slice so callers can reorder their copy.
//
//	[]Operation{{Name: "reindex"}, {Name: "repair.read"}}
func List() []Operation {
	out := make([]Operation, 0, len(registry))
	for name, create := range registry {
		out = append(out, create(name))
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}
