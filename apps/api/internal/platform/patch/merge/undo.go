package merge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"kun-galgame-patch-api/internal/infrastructure/database"

	"github.com/jackc/pgx/v5"
)

// UndoReport is what an undo did, kept on the record for the admin merge page.
// DeletedSince rows were removed by their owner, or their owner purged, after
// the merge and stay gone; Conflicts, MovedElsewhere and Notes are what a
// person has to look at.
type UndoReport struct {
	RecordID       int64              `json:"record_id"`
	Action         Action             `json:"action"`
	MovedBack      map[string]int     `json:"moved_back,omitempty"`
	Reinserted     map[string]int     `json:"reinserted,omitempty"`
	KeptOnSurvivor map[string]int     `json:"kept_on_survivor,omitempty"`
	DeletedSince   map[string][]int64 `json:"deleted_since,omitempty"`
	Conflicts      map[string][]int64 `json:"conflicts,omitempty"`
	MovedElsewhere map[string][]int64 `json:"moved_elsewhere,omitempty"`
	Notes          []string           `json:"notes,omitempty"`
}

func (r *UndoReport) Incomplete() bool {
	return len(r.Conflicts) > 0 || len(r.MovedElsewhere) > 0 || len(r.Notes) > 0
}

func (r *UndoReport) count(m *map[string]int, table string, n int) {
	if n == 0 {
		return
	}
	if *m == nil {
		*m = map[string]int{}
	}
	(*m)[table] += n
}

func (r *UndoReport) list(m *map[string][]int64, table string, id int64) {
	if *m == nil {
		*m = map[string][]int64{}
	}
	(*m)[table] = append((*m)[table], id)
}

type recordRow struct {
	TableName string
	RowID     int64
	Change    string
	Value     json.RawMessage
}

// The column besides galgame_id that a child table keeps unique per page.
var uniquePeer = map[string]string{
	"patch_link":                     "name",
	"user_patch_contribute_relation": "user_id",
	"user_patch_favorite_relation":   "user_id",
}

// undo is one run inside one transaction, so it carries its context.
type undo struct {
	ctx          context.Context
	tx           pgx.Tx
	oldID        int
	newID        int
	action       Action
	survivorVndb string
	rows         []recordRow
	report       *UndoReport
	// Pages a recorded row may be taken back from: the survivor and every page
	// it was merged into since. A row anywhere else was moved by something
	// else, an earlier undo included, and stays.
	allowed     map[int]bool
	touched     map[int]bool
	createdStub bool
	columns     map[string][]string
}

// Record is one applied merge an undo can put back.
type Record struct {
	ID     int64
	OldID  int
	NewID  int
	Action Action
}

// OpenRecords are the merges of oldID not undone yet, newest first. None: the
// merge predates the records (052) or was undone already.
func OpenRecords(ctx context.Context, db database.Conn, oldID int) ([]Record, error) {
	recs, err := database.Rows[Record](ctx, db, `
		SELECT id, old_id, new_id, action FROM patch_merge_record
		WHERE old_id = $1 AND undone_at IS NULL ORDER BY id DESC`, oldID)
	if err != nil {
		return nil, fmt.Errorf("find merge records: %w", err)
	}
	return recs, nil
}

// FailedRecord is an open record whose last undo failed, by id: the only kind
// the admin page may run again. A merge catalog has not undone is never one.
func FailedRecord(ctx context.Context, db database.Conn, id int64) (*Record, error) {
	return findRecord(ctx, db, `id = $1 AND undo_report->'error' IS NOT NULL`, id, "")
}

// LockFailedRecord is FailedRecord under a row lock held to the end of tx. A
// second retry waits on it and then finds the record undone.
func LockFailedRecord(ctx context.Context, tx pgx.Tx, id int64) (*Record, error) {
	return findRecord(ctx, tx, `id = $1 AND undo_report->'error' IS NOT NULL`, id, " FOR UPDATE")
}

var ErrAlreadyUndone = errors.New("merge record already undone")

func findRecord(ctx context.Context, db database.Conn, where string, arg any, lock string) (*Record, error) {
	recs, err := database.Rows[Record](ctx, db, `
		SELECT id, old_id, new_id, action FROM patch_merge_record
		WHERE `+where+` AND undone_at IS NULL ORDER BY id DESC LIMIT 1`+lock, arg)
	if err != nil {
		return nil, fmt.Errorf("find merge record: %w", err)
	}
	if len(recs) == 0 {
		return nil, nil
	}
	return &recs[0], nil
}

// Undo puts back what rec moved, inside tx. survivorVndb is the survivor's
// VNDB id for a page it may need again, resolved before the transaction so no
// catalog call holds the locks; "" falls back to a placeholder.
func Undo(ctx context.Context, tx pgx.Tx, rec *Record, survivorVndb string) (*UndoReport, error) {
	open, err := database.Value[bool](ctx, tx, `SELECT undone_at IS NULL FROM patch_merge_record WHERE id = $1 FOR UPDATE`, rec.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("lock merge record: %w", err)
	}
	if !open {
		return nil, ErrAlreadyUndone
	}
	u := &undo{ctx: ctx, tx: tx, oldID: rec.OldID, newID: rec.NewID, action: rec.Action,
		survivorVndb: survivorVndb, touched: map[int]bool{}, columns: map[string][]string{},
		report: &UndoReport{RecordID: rec.ID, Action: rec.Action}}
	u.rows, err = database.Rows[recordRow](ctx, tx, `
		SELECT table_name, row_id, change, value FROM patch_merge_record_row
		WHERE record_id = $1 ORDER BY id`, rec.ID)
	if err != nil {
		return nil, fmt.Errorf("load merge record rows: %w", err)
	}
	if err := u.loadAllowed(); err != nil {
		return nil, err
	}

	if rec.Action != ActionLedger {
		restored, err := u.restorePages()
		if err != nil {
			return nil, err
		}
		if restored {
			if err := u.restoreChildren(); err != nil {
				return nil, err
			}
			if err := u.settlePages(); err != nil {
				return nil, err
			}
		}
	}
	if err := u.restoreRedirects(); err != nil {
		return nil, err
	}
	for _, id := range []int{rec.OldID, rec.NewID} {
		if err := EnqueuePresentation(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	body, _ := json.Marshal(u.report)
	if _, err := tx.Exec(ctx,
		`UPDATE patch_merge_record SET undone_at = now(), undo_report = $1 WHERE id = $2`, string(body), rec.ID,
	); err != nil {
		return nil, fmt.Errorf("close merge record: %w", err)
	}
	return u.report, nil
}

// MarkFailed keeps rec open with the reason its undo failed, for the admin
// page to show and retry.
func MarkFailed(ctx context.Context, db database.Conn, recordID int64, cause error) error {
	_, err := db.Exec(ctx, `
		UPDATE patch_merge_record
		SET undo_report = jsonb_build_object('error', $1::text, 'failed_at', now())
		WHERE id = $2`, cause.Error(), recordID)
	return err
}

// A merge whose undo failed has lost its redirect but not its effect, so the
// chain follows the failed record as well as the redirect.
func (u *undo) loadAllowed() error {
	u.allowed = map[int]bool{u.newID: true}
	queue := []int{u.newID}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		next, err := database.Column[int](u.ctx, u.tx, `
			SELECT new_id FROM patch_redirect WHERE scope = 'merge' AND old_id = $1
			UNION
			SELECT new_id FROM patch_merge_record
			WHERE old_id = $1 AND undone_at IS NULL AND undo_report->'error' IS NOT NULL`, at)
		if err != nil {
			return fmt.Errorf("follow merges of %d: %w", at, err)
		}
		for _, n := range next {
			if !u.allowed[n] {
				u.allowed[n] = true
				queue = append(queue, n)
			}
		}
	}
	return nil
}

func (u *undo) find(table, change string, rowID int64) json.RawMessage {
	for i := range u.rows {
		r := &u.rows[i]
		if r.TableName == table && r.Change == change && r.RowID == rowID {
			return r.Value
		}
	}
	return nil
}

func (u *undo) of(table, change string) []recordRow {
	var out []recordRow
	for _, r := range u.rows {
		if r.TableName == table && r.Change == change {
			out = append(out, r)
		}
	}
	return out
}

func (u *undo) exists(table string, id int64) (bool, error) {
	return database.Value[bool](u.ctx, u.tx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE id = $1)`, table), id)
}

func (u *undo) note(format string, args ...any) {
	u.report.Notes = append(u.report.Notes, fmt.Sprintf(format, args...))
}
