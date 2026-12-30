SELECT SUBSTRING(CAST(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.read') AS BINARY), 1, $3),
       COALESCE(SUBSTRING(JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.audit_format_version')), 1, 7), '0'),
       COALESCE(SUBSTRING(JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.operation_class')), 1, 65), ''),
       COALESCE(SUBSTRING(JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.phase')), 1, 65), ''),
       COALESCE(SUBSTRING(outcome, 1, 65), '')
  FROM audit.events
 WHERE org_id = $1 AND event_id = $2
 LIMIT 2
