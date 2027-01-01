SELECT org_id, notarized_at, merkle_root, signature, signing_key, signing_host
  FROM audit.notarizations
 WHERE (? IS NULL OR notarized_at >= ?)
   AND (? IS NULL OR notarized_at < ?)
   AND (? IS NULL OR notarized_at > ? OR (notarized_at = ? AND org_id > ?))
 ORDER BY notarized_at, org_id
 LIMIT ?
