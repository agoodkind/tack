UPDATE audit.event_parts SET payload = CAST(REPEAT('a', 65537) AS BINARY)
 WHERE org_id = ? AND event_id = ? AND part_index = 0
