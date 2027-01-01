UPDATE audit.events
   SET context = CAST(JSON_SET(CONVERT(context USING utf8mb4), '$.audit_format_version', '2') AS BINARY)
 WHERE org_id = ? AND event_id = ?
