SELECT COUNT(*)
  FROM audit.events
 WHERE action = ?
   AND event_time >= ?
