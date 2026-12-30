package telemetry

import (
	"context"

	"goodkind.io/gklog/trace"
)

// Op starts a timer for a storage or resolver operation.
//
// Defer the returned function with a pointer to the operation error so
// trace.Op records the outcome. A node lookup can use this operation name.
//
//	"store.node.get"
func Op(ctx context.Context, name string) func(err *error) {
	return trace.Op(ctx, name)
}

// FDBOp adds FoundationDB transaction counts to [Op].
//
// FoundationDB adapters defer the returned function with a pointer to the
// operation error. Success increments the transaction count. Failure
// increments the error count.
//
//	tack_fdb_tx_total: 1
//	tack_fdb_tx_err_total: 0
func FDBOp(ctx context.Context, name string) func(err *error) {
	end := trace.Op(ctx, name)

	return func(errp *error) {
		if errp != nil && *errp != nil {
			IncFDBTxErr()
		} else {
			IncFDBTx()
		}

		end(errp)
	}
}
