UPDATE audit.events
   SET context = CAST(JSON_SET(CONVERT(context USING utf8mb4), '$.read.count', 1, '$.read.manifest_parts', 1, '$.read.manifest_sha256', ?) AS BINARY)
 WHERE org_id = ? AND event_id = ?
