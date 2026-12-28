-- name: GetRepack :one
SELECT * FROM patch_resource_repack WHERE resource_id = $1;

-- name: IsForgeZip :one
SELECT EXISTS (SELECT 1 FROM patch_resource_normalize WHERE artifact_uuid = $1);

-- The change feed after (txid, seq). The xmin bound is what keeps it gapless;
-- migration 048 says why.
-- name: ListChanges :many
SELECT seq, txid::text::bigint AS txid, resource_id, patch_id, storage, kind, changed_at
FROM patch_resource_change
WHERE (txid, seq) > (@after_txid::text::xid8, @after_seq::bigint)
  AND txid < pg_snapshot_xmin(pg_current_snapshot())
ORDER BY patch_resource_change.txid, seq
LIMIT @page_limit::int;
