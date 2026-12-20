SELECT event_id, event
  FROM audit.pending_events
 WHERE JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.verb')) = ?
   AND JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.entity.id')) = ?
