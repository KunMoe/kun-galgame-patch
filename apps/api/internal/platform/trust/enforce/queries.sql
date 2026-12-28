-- name: ClaimDisposition :execrows
INSERT INTO trust_disposition_applied (disposition_id, action) VALUES (@disposition_id, @action)
ON CONFLICT DO NOTHING;

-- name: AdvanceWatermark :execrows
INSERT INTO trust_subject_watermark (subject_kind, subject_id, disposition_id)
VALUES (@subject_kind, @subject_id, @disposition_id)
ON CONFLICT (subject_kind, subject_id) DO UPDATE
SET disposition_id = EXCLUDED.disposition_id, updated_at = now()
WHERE trust_subject_watermark.disposition_id < EXCLUDED.disposition_id;
