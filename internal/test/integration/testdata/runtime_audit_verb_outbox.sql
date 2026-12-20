SELECT event
  FROM audit.pending_events
 WHERE JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.verb')) = ?
   AND JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.actor.id')) = ?
 ORDER BY created_at ASC, event_id ASC
