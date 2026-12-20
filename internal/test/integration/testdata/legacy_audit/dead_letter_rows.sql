SELECT COUNT(*)
  FROM audit.events_dlq
 WHERE LOCATE(?, CONVERT(payload USING utf8mb4)) > 0
