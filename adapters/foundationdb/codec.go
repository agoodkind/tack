package foundationdb

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
)

func readSessionValue[Value sessionValue](
	tr fdb.ReadTransaction,
	key []byte,
	value *Value,
) (bool, error) {
	countSessionRead(tr)
	encoded, err := tr.Get(fdb.Key(key)).Get()
	if err != nil {
		return false, sessionStepError{operation: "read search session value", err: err}
	}

	if len(encoded) == 0 {
		return false, nil
	}

	if err := json.Unmarshal(encoded, value); err != nil {
		return false, sessionStepError{operation: "decode search session value", err: err}
	}

	return true, nil
}

func writeSessionValue[Value sessionValue](
	transaction fdb.Transaction,
	key []byte,
	value Value,
	limit int,
) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return sessionStepError{operation: "encode search session value", err: err}
	}

	if len(encoded) > limit {
		operation := fmt.Sprintf(
			"search session value contains %d bytes, above the %d-byte bound",
			len(encoded),
			limit,
		)

		return sessionStepError{operation: operation, err: searchdomain.ErrInvalidQuery}
	}

	transaction.Set(fdb.Key(key), encoded)

	return nil
}

// sessionStepError adds operation context to a session step failure. The
// transaction boundary logs it once.
type sessionStepError struct {
	operation string
	err       error
}

func (e sessionStepError) Error() string { return e.operation + ": " + e.err.Error() }

func (e sessionStepError) Unwrap() error { return e.err }

// isSessionOutcome reports whether err is an expected session state rather
// than a storage failure.
func isSessionOutcome(err error) bool {
	return errors.Is(err, searchdomain.ErrSessionChanged) ||
		errors.Is(err, searchdomain.ErrSessionExpired) ||
		errors.Is(err, searchdomain.ErrSessionNotFound) ||
		errors.Is(err, searchdomain.ErrInvalidQuery)
}
