package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
)

// canonicalValue preserves array order and the final value of each object
// key. Ledger hashes use encoding/json's original float64 and string rules.
type canonicalValue struct {
	object map[string]canonicalValue
	array  []canonicalValue
	scalar []byte
}

func canonicalJSON(raw []byte) ([]byte, error) {
	value, err := readCanonical(json.NewDecoder(bytes.NewReader(raw)))
	if err != nil {
		slog.Error("audit.hash.decode_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("decode audit hash payload: %w", err)
	}

	var buf bytes.Buffer
	if err := value.write(&buf); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func readCanonical(decoder *json.Decoder) (canonicalValue, error) {
	token, err := decoder.Token()
	if err != nil {
		slog.Error("audit.hash.token_failed", slog.String("err", err.Error()))

		return canonicalValue{}, fmt.Errorf("read audit value: %w", err)
	}

	var value canonicalValue
	switch token {
	case json.Delim('{'):
		value.object = make(map[string]canonicalValue)

		for decoder.More() {
			key, keyErr := decoder.Token()
			if keyErr != nil {
				return canonicalValue{}, fmt.Errorf("read audit key: %w", keyErr)
			}

			name, ok := key.(string)
			if !ok {
				return canonicalValue{}, validationError("audit key must be a string")
			}

			child, childErr := readCanonical(decoder)
			if childErr != nil {
				return canonicalValue{}, childErr
			}

			value.object[name] = child
		}
	case json.Delim('['):
		value.array = []canonicalValue{}

		for decoder.More() {
			child, childErr := readCanonical(decoder)
			if childErr != nil {
				return canonicalValue{}, childErr
			}

			value.array = append(value.array, child)
		}
	default:
		value.scalar, err = json.Marshal(token)
		if err != nil {
			return canonicalValue{}, fmt.Errorf("encode audit scalar: %w", err)
		}

		return value, nil
	}

	if _, err = decoder.Token(); err != nil {
		return canonicalValue{}, fmt.Errorf("close audit container: %w", err)
	}

	return value, nil
}

func (value canonicalValue) write(buf *bytes.Buffer) error {
	switch {
	case value.object != nil:
		buf.WriteByte('{')

		for index, name := range slices.Sorted(maps.Keys(value.object)) {
			if index > 0 {
				buf.WriteByte(',')
			}

			key, err := json.Marshal(name)
			if err != nil {
				slog.Error("audit.hash.key_failed", slog.String("err", err.Error()))

				return fmt.Errorf("encode audit object key: %w", err)
			}

			buf.Write(key)
			buf.WriteByte(':')
			if err := value.object[name].write(buf); err != nil {
				return err
			}
		}

		buf.WriteByte('}')
	case value.array != nil:
		buf.WriteByte('[')

		for index, child := range value.array {
			if index > 0 {
				buf.WriteByte(',')
			}

			if err := child.write(buf); err != nil {
				return err
			}
		}

		buf.WriteByte(']')
	default:
		buf.Write(value.scalar)
	}

	return nil
}
