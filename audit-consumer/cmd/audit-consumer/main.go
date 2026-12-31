// Package main runs the audit consumer. It tails the Kafka topic the producer
// writes to, records each event in TiDB audit.events, and runs the
// embedded notarizer.
package main

import (
	"log/slog"
	"os"

	auditconsumer "goodkind.io/tack/audit-consumer"
)

func main() {
	err := auditconsumer.Execute()
	if err != nil {
		slog.Error("audit_consumer.exit", slog.Any("err", err))
		os.Exit(1)
	}
}
