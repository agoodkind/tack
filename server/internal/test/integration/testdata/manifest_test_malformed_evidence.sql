UPDATE audit.events
   SET context = CAST(JSON_SET(CONVERT(context USING utf8mb4), '$.read.unexpected', true) AS BINARY)
 WHERE org_id = ? AND event_id = ?
