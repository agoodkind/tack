package charts

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"
)

func newListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Write the chart matrix for GitHub Actions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			names, err := json.Marshal(publishedCharts)
			if err != nil {
				slog.Error("charts.encode_failed", slog.Any("error", err))

				return fmt.Errorf("encode published chart names: %w", err)
			}

			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "names=%s\n", names); err != nil {
				slog.Error("charts.list_failed", slog.Any("error", err))

				return fmt.Errorf("write published chart names: %w", err)
			}

			return nil
		},
	}
}
