package charts_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"goodkind.io/tack/ci/internal/charts"
)

func TestListPublishedCharts(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer

	command := charts.NewCommand()
	command.SetArgs([]string{"list"})
	command.SetOut(&output)

	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}

	key, value, found := strings.Cut(output.String(), "=")
	if !found || key != "names" {
		t.Fatalf("missing chart matrix output in %q", output.String())
	}

	var names []string
	if err := json.Unmarshal([]byte(value), &names); err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(names, "tack-opensearch") {
		t.Fatalf("missing OpenSearch chart in %v", names)
	}

	if slices.Contains(names, "tack-seaweedfs-backup") {
		t.Fatalf("unexpected SeaweedFS chart in %v", names)
	}
}
