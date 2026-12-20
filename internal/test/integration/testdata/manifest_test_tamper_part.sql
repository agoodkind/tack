UPDATE audit.event_parts SET payload = CONCAT(payload, UNHEX('20'))
 WHERE org_id = ? AND event_id = ? AND part_index = 0
