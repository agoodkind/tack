SELECT COUNT(*),
       COALESCE(SUM(OCTET_LENGTH(context) + OCTET_LENGTH(delta) + COALESCE(OCTET_LENGTH(error), 0) + COALESCE(OCTET_LENGTH(extra), 0)), 0)
  FROM audit.events
 WHERE org_id = ?
