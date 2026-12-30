package testenv

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type macRunnerSummary struct {
	Name                   string                              `json:"name"`
	RunnerID               string                              `json:"runner_id,omitempty"`
	RuntimeExit            *int                                `json:"runtime_exit,omitempty"`
	ExitCode               int                                 `json:"exit_code"`
	Interrupted            bool                                `json:"interrupted"`
	Started                bool                                `json:"started"`
	AttachComplete         bool                                `json:"attach_complete"`
	FinalLogsComplete      bool                                `json:"final_logs_complete"`
	EventsComplete         bool                                `json:"events_complete"`
	Error                  string                              `json:"error,omitempty"`
	Stages                 []macRunnerStage                    `json:"stages"`
	CreatedIDs             []string                            `json:"created_ids"`
	AnonymousVolumes       map[string]bool                     `json:"anonymous_volumes"`
	TemporaryVolumes       map[string]macRunnerTemporaryVolume `json:"temporary_volumes"`
	Wait                   *macRunnerWaitEvidence              `json:"wait,omitempty"`
	Preserved              macRunnerBaseline                   `json:"preserved"`
	Baseline               macRunnerBaseline                   `json:"baseline"`
	RemovedElsewhere       []string                            `json:"baseline_removed_elsewhere"`
	Operations             []macRunnerOperation                `json:"operations"`
	UnknownResources       []string                            `json:"unknown_resources"`
	CleanupComplete        bool                                `json:"outer_cleanup_complete"`
	Caches                 map[string]bool                     `json:"caches"`
	NetworkID              string                              `json:"network_id,omitempty"`
	NetworkCreated         bool                                `json:"network_created"`
	InnerAttribution       string                              `json:"inner_attribution"`
	Fixtures               macRunnerFixtureEvidence            `json:"fixtures"`
	AttributionComplete    bool                                `json:"fixture_attribution_complete"`
	FixtureCleanupComplete bool                                `json:"fixture_cleanup_complete"`
	FullCleanupComplete    bool                                `json:"full_cleanup_complete"`
}

func (execution *macRunnerExecution) write(name, contents string) {
	slog.Debug("testenv.run_mac.evidence_write", slog.String("artifact", name))
	path := filepath.Join(execution.prepared.options.EvidenceDirectory, name)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		execution.evidenceErrors = append(
			execution.evidenceErrors,
			fmt.Errorf("write evidence %s: %w", path, err),
		)
	}
}

func writeMacRunnerJSON[T macRunnerEvidenceValue](
	execution *macRunnerExecution,
	name string,
	value T,
) {
	contents, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		execution.evidenceErrors = append(
			execution.evidenceErrors,
			fmt.Errorf("encode evidence %s: %w", name, err),
		)

		return
	}

	execution.write(name, string(contents)+"\n")
}

func (execution *macRunnerExecution) open(name string) (*os.File, error) {
	path := filepath.Join(execution.prepared.options.EvidenceDirectory, name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, macRunnerFailure("open evidence "+path, err)
	}

	return file, nil
}

func (execution *macRunnerExecution) status(name string, err error) {
	code := 0
	if err != nil {
		code = 1
		execution.write(strings.TrimSuffix(name, ".exit")+".error", err.Error()+"\n")
	}

	execution.write(name, strconv.Itoa(code)+"\n")
}
