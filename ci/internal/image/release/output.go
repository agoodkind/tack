package release

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
)

const outputFilePermBits = 0o666

type digestPayload struct {
	ServerDigest     string `json:"server_digest"`
	ConsumerDigest   string `json:"consumer_digest"`
	OpsDigest        string `json:"ops_digest"`
	OpenSearchDigest string `json:"opensearch_digest"`
}

type dispatchInputsPayload struct {
	SourceRepository string `json:"source_repository"`
	Commit           string `json:"commit"`
	Digests          string `json:"digests"`
}

func encodeDispatchInputs(
	sourceRepository string,
	commitSHA string,
	serverDigest string,
	consumerDigest string,
	opsDigest string,
	openSearchDigest string,
) (string, error) {
	digestsJSON, err := json.Marshal(digestPayload{
		ServerDigest:     serverDigest,
		ConsumerDigest:   consumerDigest,
		OpsDigest:        opsDigest,
		OpenSearchDigest: openSearchDigest,
	})
	if err != nil {
		slog.Error("release.digests_marshal_failed", slog.Any("error", err))

		return "", fmt.Errorf("encode release digests JSON: %w", err)
	}

	inputsJSON, err := json.Marshal(dispatchInputsPayload{
		SourceRepository: sourceRepository,
		Commit:           commitSHA,
		Digests:          string(digestsJSON),
	})
	if err != nil {
		slog.Error("release.dispatch_inputs_marshal_failed", slog.Any("error", err))

		return "", fmt.Errorf("encode workflow dispatch inputs JSON: %w", err)
	}

	return string(inputsJSON), nil
}

func appendOutputFile(path, content string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, outputFilePermBits)
	if err != nil {
		return &os.PathError{Op: "open release digests output file", Path: path, Err: err}
	}

	_, err = file.WriteString(content)
	if err != nil {
		writeErr := &os.PathError{Op: "write release digests output file", Path: path, Err: err}

		closeErr := file.Close()
		if closeErr != nil {
			slog.Error(
				"release.output_file_close_failed",
				slog.String("path", path),
				slog.Any("error", closeErr),
			)
		}

		return writeErr
	}

	err = file.Close()
	if err != nil {
		return &os.PathError{Op: "close release digests output file", Path: path, Err: err}
	}

	return nil
}
