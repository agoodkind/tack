package auditmigration

func deliveryHistoryTables() []copyTable {
	return []copyTable{
		newCopyTable(
			"audit.projected_events",
			"audit.projected_events",
			[]copyColumn{
				{columnEventID, uuidColumn},
			},
			[]copyColumn{
				{"projected_at", timeColumn},
			},
		),
		newCopyTable(
			"audit.consumer_offsets",
			"audit.consumer_offsets",
			[]copyColumn{
				{"consumer_group", textColumn},
				{"topic", textColumn},
				{"partition", numberColumn},
			},
			[]copyColumn{
				{"offset", numberColumn},
				{columnUpdatedAt, timeColumn},
			},
		),
		newCopyTable(
			"audit.events_dlq",
			"audit.events_dlq",
			[]copyColumn{
				{"topic", textColumn},
				{"partition", numberColumn},
				{"offset", numberColumn},
			},
			[]copyColumn{
				{"received_at", timeColumn},
				{columnPayload, blobColumn},
				{"error", textColumn},
				{"attempt_count", numberColumn},
				{"last_attempt_at", timeColumn},
			},
		),
		newCopyTable(
			"audit.completed_transports",
			"audit.completed_transports",
			[]copyColumn{
				{columnEventID, uuidColumn},
			},
			[]copyColumn{
				{"transport_digest", textColumn},
				{"completed_at", timeColumn},
			},
		),
	}
}
