//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"goodkind.io/tack/testenv"
)

type macCorrectionSummary struct {
	RunnerID string `json:"runner_id"`
	Wait     *struct {
		Response         *container.WaitResponse `json:"response"`
		Error            string                  `json:"error"`
		ReceiverComplete bool                    `json:"receiver_complete"`
	} `json:"wait"`
	TemporaryVolumes map[string]struct {
		Name          string `json:"name"`
		IdentityError string `json:"identity_error"`
		Absent        bool   `json:"absent"`
	} `json:"temporary_volumes"`
	UnknownResources []string `json:"unknown_resources"`
}

func macCorrectionEvidence(t *testing.T, directory string) macCorrectionSummary {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(directory, "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	var summary macCorrectionSummary
	if err := json.Unmarshal(contents, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Wait == nil || !summary.Wait.ReceiverComplete {
		t.Fatalf("Docker wait receiver did not complete: %s", contents)
	}
	return summary
}

func TestMacRunnerDockerWaitEvidenceFailure(t *testing.T) {
	options, docker, _ := macDockerFixture(t)
	options.TestArguments = []string{
		"-run=^TestMacRunnerSignal$",
		"-count=1",
		"-timeout=3m",
		"-tags=macrunnerfixture,runtimeaudit",
	}
	blocked := make(chan error, 1)
	go func() { blocked <- macBlockStateEvidence(t.Context(), options.EvidenceDirectory) }()
	result, err := testenv.RunMacTests(t.Context(), options)
	if blockErr := <-blocked; blockErr != nil {
		t.Fatal(blockErr)
	}
	if err == nil || !strings.Contains(err.Error(), "states.jsonl") || result.ExitCode != 1 {
		t.Fatalf(
			"state evidence failure did not preserve its primary error: result=%+v error=%v",
			result,
			err,
		)
	}
	macRuntimeEvidence(t, options, docker)
	macCorrectionEvidence(t, options.EvidenceDirectory)
}

func macBlockStateEvidence(ctx context.Context, directory string) error {
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			_, err := os.Stat(directory)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			return os.WriteFile(
				filepath.Join(directory, "states.jsonl"),
				[]byte("{\"fixture\":\"reserve the state evidence file before runtime\"}\n"),
				0o600,
			)
		case <-bounded.Done():
			return bounded.Err()
		}
	}
}
