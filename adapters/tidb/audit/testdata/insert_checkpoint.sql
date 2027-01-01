INSERT INTO audit.notarizations
    (org_id, notarized_at, merkle_root, shard_heads, signature, signing_key, signing_host)
VALUES (?, ?, ?, '[]', ?, ?, 'signer-test')
