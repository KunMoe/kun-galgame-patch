package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/admin/repository/sqlcgen"
	patchMerge "kun-galgame-patch-api/internal/platform/patch/merge"

	"github.com/jackc/pgx/v5"
)

var ErrNoFailedUndo = errors.New("this merge has no failed undo to retry")

// MergeRecord is one catalog merge the merge cron applied (052), with what an
// undo of it did. UndoReport is null until catalog revokes the merge.
type MergeRecord struct {
	ID         int64           `json:"id"`
	OldID      int             `json:"old_id"`
	NewID      int             `json:"new_id"`
	Action     string          `json:"action"`
	AppliedAt  time.Time       `json:"applied_at"`
	UndoneAt   *time.Time      `json:"undone_at"`
	UndoReport json.RawMessage `json:"undo_report"`
	Rows       int             `json:"rows"`
}

// ListMergeRecords pages the records newest first. issuesOnly keeps the undone
// ones whose report lists rows that could not go back.
func (r *AdminRepository) ListMergeRecords(ctx context.Context, offset, limit int, issuesOnly bool) ([]MergeRecord, int64, error) {
	total, err := r.q.CountMergeRecords(ctx, issuesOnly)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.q.ListMergeRecords(ctx, sqlcgen.ListMergeRecordsParams{
		IssuesOnly: issuesOnly, PageOffset: offset, PageLimit: limit,
	})
	out := make([]MergeRecord, len(rows))
	for i, m := range rows {
		out[i] = MergeRecord{
			ID: m.ID, OldID: m.OldID, NewID: m.NewID, Action: m.Action, AppliedAt: m.AppliedAt, UndoneAt: m.UndoneAt,
			UndoReport: m.UndoReport, Rows: int(m.MovedRows),
		}
	}
	return out, total, err
}

// RetryMergeUndo runs a failed undo again. A second failure is recorded the
// same way and returned.
func (r *AdminRepository) RetryMergeUndo(ctx context.Context, recordID int64, vndbOf func(int) string) (*patchMerge.UndoReport, error) {
	rec, err := patchMerge.FailedRecord(ctx, r.pool, recordID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrNoFailedUndo
	}
	vndb := ""
	if rec.Action == patchMerge.ActionRenumber && vndbOf != nil {
		vndb = vndbOf(rec.NewID)
	}
	var report *patchMerge.UndoReport
	if err := database.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		locked, err := patchMerge.LockFailedRecord(ctx, tx, recordID)
		if err != nil {
			return err
		}
		if locked == nil {
			return ErrNoFailedUndo
		}
		report, err = patchMerge.Undo(ctx, tx, locked, vndb)
		return err
	}); err != nil {
		if errors.Is(err, ErrNoFailedUndo) || errors.Is(err, patchMerge.ErrAlreadyUndone) {
			return nil, ErrNoFailedUndo
		}
		if merr := patchMerge.MarkFailed(ctx, r.pool, rec.ID, err); merr != nil {
			return nil, merr
		}
		return nil, err
	}
	return report, nil
}
