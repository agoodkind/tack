package search

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/telemetry"
)

// Mapping returns the strict native semantic mapping.
//
// The mapping defines the fields for one index.
//
//	mappingDef{}
func (s IndexSpec) Mapping(ctx context.Context) (mappingDef, error) {
	properties, err := mappingProperties(ctx, s.Model)
	if err != nil {
		return mappingDef{}, err
	}

	return mappingDef{
		Dynamic: "strict",
		Meta: mappingMeta{
			MappingVersion:  s.MappingVersion,
			ModelID:         s.Model.ID,
			TokenizerSHA256: s.Model.TokenizerDigest,
		},
		Properties: properties,
	}, nil
}

// documentFieldTypes returns the fixed scalar document properties and their
// OpenSearch types.
const (
	pageTextField       = "page_text"
	nodeIDField         = "node_id"
	retiredField        = "retired"
	keywordType         = "keyword"
	longType            = "long"
	chunkCharacterLimit = 160
	pruneRatio          = 0.1
)

func documentFieldTypes() map[string]string {
	return map[string]string{
		nodeIDField:          keywordType,
		"node_type":          keywordType,
		"node_revision":      keywordType,
		"projection_version": keywordType,
		"page_ordinal":       longType,
		"name":               "text",
		retiredField:         "boolean",
		"search_generation":  longType,
	}
}

func mappingProperties(ctx context.Context, model ModelInfo) (map[string]json.RawMessage, error) {
	properties := map[string]json.RawMessage{}

	for key, value := range documentFieldTypes() {
		encoded, err := json.Marshal(fieldDef{Type: value})
		if err != nil {
			return nil, mappingEncodeError(ctx, key, err)
		}

		properties[key] = encoded
	}

	access, err := json.Marshal(accessDef{
		Dynamic: "strict",
		Fields: map[string]fieldDef{
			"versions":   {Type: keywordType},
			"keys":       {Type: keywordType},
			"generation": {Type: longType},
		},
	})
	if err != nil {
		return nil, mappingEncodeError(ctx, "access", err)
	}

	properties["access"] = access
	semantic, err := json.Marshal(semanticDef{
		Type:                  "semantic",
		RawFieldType:          "text",
		ModelID:               model.ID,
		SemanticInfoFieldName: generatedSemanticField,
		Chunking: []semanticChunking{
			{
				Algorithm: "fixed_char_length",
				Parameters: chunkParameters{
					CharLimit:     chunkCharacterLimit,
					OverlapRate:   0,
					MaxChunkLimit: -1,
				},
			},
		},
		SparseEncodingConfig:  sparseEncodingConfig{PruneType: "max_ratio", PruneRatio: pruneRatio},
		SkipExistingEmbedding: true,
	})
	if err != nil {
		return nil, mappingEncodeError(ctx, pageTextField, err)
	}

	properties[pageTextField] = semantic

	return properties, nil
}

func mappingEncodeError(ctx context.Context, field string, err error) error {
	wrapped := fmt.Errorf("encode mapping field %s: %w", field, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.mapping.encode_failed",
		slog.String("err", wrapped.Error()),
		slog.String("field", field),
	)

	return loggedModelError{err: wrapped}
}
