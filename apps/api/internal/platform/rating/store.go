package rating

import (
	"context"
	stderrors "errors"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/rating/sqlcgen"
	"kun-galgame-patch-api/pkg/catalogv2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = stderrors.New("rating not found")

type Row = sqlcgen.GalgameRating

func rowOf(r *catalogv2.UserRating) Row {
	a := r.Aspects
	row := Row{
		ID: r.ID, WorkID: r.WorkID, UserID: r.UserID, Overall: r.Overall,
		Art: a.Art, Story: a.Story, Music: a.Music, Character: a.Character,
		Route: a.Route, System: a.System, Voice: a.Voice, ReplayValue: a.ReplayValue,
		Recommend: r.Recommend, SpoilerLevel: r.SpoilerLevel, ShortSummary: r.ShortSummary,
		ShortSummaryHTML: r.ShortSummaryHTML, ShortSummaryText: r.ShortSummaryText,
		ShortSummaryHasSpoiler: r.ShortSummaryHasSpoiler, ClientID: r.ClientID, Site: r.Site,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.State != "" {
		state := r.State
		row.AuthorState, row.AuthorCompletion = &state, r.Completion
	}
	return row
}

type Store struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: sqlcgen.New(pool)}
}

// Mirror writes NextMoe's copy of one rating and reports whether anything
// changed. An unchanged row is not rewritten: every drain replays the partial
// page after its cursor, and the write-through after a save replays it again.
// Another id on the same (user, work) is a rating that was replaced and whose
// deletion has not reached the feed yet.
func (s *Store) Mirror(ctx context.Context, r *catalogv2.UserRating) (bool, error) {
	row := rowOf(r)
	changed := false
	err := database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.DeleteReplacedRating(ctx, sqlcgen.DeleteReplacedRatingParams{
			UserID: row.UserID, WorkID: row.WorkID, ID: row.ID,
		}); err != nil {
			return err
		}
		n, err := q.MirrorRating(ctx, mirrorParams(row))
		changed = n > 0
		return err
	})
	return changed, err
}

func mirrorParams(r Row) sqlcgen.MirrorRatingParams {
	return sqlcgen.MirrorRatingParams{
		ID: r.ID, WorkID: r.WorkID, UserID: r.UserID, Overall: r.Overall,
		Art: r.Art, Story: r.Story, Music: r.Music, Character: r.Character,
		Route: r.Route, System: r.System, Voice: r.Voice, ReplayValue: r.ReplayValue,
		Recommend: r.Recommend, SpoilerLevel: r.SpoilerLevel, ShortSummary: r.ShortSummary,
		ShortSummaryHTML: r.ShortSummaryHTML, ShortSummaryText: r.ShortSummaryText,
		ShortSummaryHasSpoiler: r.ShortSummaryHasSpoiler,
		AuthorState:            r.AuthorState, AuthorCompletion: r.AuthorCompletion,
		ClientID: r.ClientID, Site: r.Site, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func (s *Store) Drop(ctx context.Context, id int64) (bool, error) {
	n, err := s.q.DeleteRating(ctx, id)
	return n > 0, err
}

func (s *Store) DropUserWork(ctx context.Context, userID int, workID int64) error {
	return s.q.DeleteUserWorkRating(ctx, sqlcgen.DeleteUserWorkRatingParams{UserID: userID, WorkID: workID})
}

func (s *Store) Get(ctx context.Context, id int64) (Row, error) {
	row, err := s.q.GetRating(ctx, id)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return Row{}, ErrNotFound
	}
	return row, err
}

func (s *Store) ListByWork(ctx context.Context, workID int64, offset, limit int) ([]Row, int64, error) {
	total, err := s.q.CountWorkRatings(ctx, workID)
	if err != nil || total == 0 {
		return []Row{}, 0, err
	}
	rows, err := s.q.ListWorkRatings(ctx, sqlcgen.ListWorkRatingsParams{WorkID: workID, PageOffset: offset, PageLimit: limit})
	return rows, total, err
}
