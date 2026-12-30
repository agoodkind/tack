package ops

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// backupStalenessReport prints a searchable line per mechanism with age,
// threshold, verdict, and provenance for terminal and journal use.
func backupStalenessReport(metrics []backupStalenessMetric) string {
	width := 0

	for _, metric := range metrics {
		if len(metric.Name) > width {
			width = len(metric.Name)
		}
	}

	var report strings.Builder

	for _, metric := range metrics {
		fmt.Fprintf(
			&report,
			"%-*s age=%s threshold=%s %s",
			width,
			metric.Name,
			backupStalenessAgeField(metric),
			backupStalenessSeconds(metric.Threshold),
			metric.verdict(),
		)
		if detail := backupStalenessDetailField(metric); detail != "" {
			report.WriteString(" " + detail)
		}

		report.WriteString("\n")
	}

	return report.String()
}

// backupStalenessAgeField prints the age or the unknown label.
func backupStalenessAgeField(metric backupStalenessMetric) string {
	if !metric.AgeKnown {
		return "unknown"
	}

	return backupStalenessSeconds(metric.Age)
}

// backupStalenessDetailField flattens provenance and external errors to one
// line per mechanism.
func backupStalenessDetailField(metric backupStalenessMetric) string {
	return strings.Join(strings.Fields(metric.Detail), " ")
}

// backupStalenessSeconds prints whole seconds, matching configured thresholds.
func backupStalenessSeconds(d time.Duration) string {
	return strconv.FormatInt(int64(d/time.Second), 10) + "s"
}

// staleBackupStalenessMetrics lists stale metrics in report order for the
// command's final error.
func staleBackupStalenessMetrics(metrics []backupStalenessMetric) []string {
	var stale []string

	for _, metric := range metrics {
		if metric.stale() {
			stale = append(stale, metric.Name)
		}
	}

	return stale
}
