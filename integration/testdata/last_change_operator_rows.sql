SELECT action,
       COALESCE(outcome, ''),
       COALESCE(JSON_UNQUOTE(JSON_EXTRACT(CONVERT(error USING utf8mb4), '$.code')), '')
  FROM audit.events
 WHERE actor_id = ?
 ORDER BY event_time ASC, event_id ASC
