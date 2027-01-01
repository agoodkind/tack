SELECT event
  FROM audit.pending_events
 WHERE JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.context.operation_id')) = ?
    OR JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.context.parent_operation_id')) = ?
 ORDER BY created_at ASC, event_id ASC
