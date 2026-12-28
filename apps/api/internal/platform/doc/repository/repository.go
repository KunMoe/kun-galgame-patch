package repository

import (
	"context"
	"strings"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/doc/model"
	"kun-galgame-patch-api/internal/platform/doc/repository/sqlcgen"
)

// DocRepository answers pgx.ErrNoRows for a document that does not exist.
type DocRepository struct {
	q *sqlcgen.Queries
}

func New(db database.Conn) *DocRepository {
	return &DocRepository{q: sqlcgen.New(db)}
}

func (r *DocRepository) GetAll(ctx context.Context, onlyPublished bool) ([]model.Doc, error) {
	rows, err := r.q.ListDocs(ctx, onlyPublished)
	out := make([]model.Doc, len(rows))
	for i, row := range rows {
		out[i] = docFromRow(row)
	}
	return out, err
}

func (r *DocRepository) GetBySlug(ctx context.Context, slug string) (*model.Doc, error) {
	return found(r.q.GetDocBySlug(ctx, slug))
}

func (r *DocRepository) GetByID(ctx context.Context, id int) (*model.Doc, error) {
	return found(r.q.GetDoc(ctx, int64(id)))
}

// Create writes the row and reads back what the database gave it.
func (r *DocRepository) Create(ctx context.Context, d *model.Doc) error {
	row, err := r.q.CreateDoc(ctx, sqlcgen.CreateDocParams{
		Slug: d.Slug, Category: d.Category, Title: d.Title, Banner: d.Banner, BannerImageHash: d.BannerImageHash,
		Description: d.Description, Date: d.Date, AuthorUID: d.AuthorUID, AuthorName: d.AuthorName,
		AuthorAvatar: d.AuthorAvatar, AuthorHomepage: d.AuthorHomepage, Pin: d.Pin, Content: d.Content,
		Status: d.Status, View: d.View, UserID: d.UserID,
	})
	if err != nil {
		return err
	}
	*d = docFromRow(row)
	return nil
}

// Edit is a change to a document; a nil field is left as it is.
type Edit struct {
	Category, Slug, Title, Description, Content, BannerImageHash, Date *string

	Status *int
	Pin    *bool
}

func (r *DocRepository) Update(ctx context.Context, id int, e Edit) error {
	return r.q.UpdateDoc(ctx, sqlcgen.UpdateDocParams{
		ID: int64(id), Category: e.Category, Slug: e.Slug, Title: e.Title, Description: e.Description,
		Content: e.Content, BannerImageHash: e.BannerImageHash, Date: e.Date, Status: e.Status, Pin: e.Pin,
	})
}

func (r *DocRepository) Delete(ctx context.Context, id int) error {
	return r.q.DeleteDoc(ctx, int64(id))
}

func (r *DocRepository) IncrementView(ctx context.Context, id int) error {
	return r.q.IncrementDocView(ctx, int64(id))
}

func found(row sqlcgen.Doc, err error) (*model.Doc, error) {
	if err != nil {
		return nil, err
	}
	d := docFromRow(row)
	return &d, nil
}

// docFromRow trims banner_image_hash: the column is char(64), so a document
// without a banner reads back as 64 spaces, which a client takes for a hash.
func docFromRow(d sqlcgen.Doc) model.Doc {
	return model.Doc{
		ID: d.ID, Slug: d.Slug, Category: d.Category, Title: d.Title, Banner: d.Banner,
		BannerImageHash: strings.TrimRight(d.BannerImageHash, " "), Description: d.Description, Date: d.Date, AuthorUID: d.AuthorUID,
		AuthorName: d.AuthorName, AuthorAvatar: d.AuthorAvatar, AuthorHomepage: d.AuthorHomepage, Pin: d.Pin,
		Content: d.Content, Status: d.Status, View: d.View, UserID: d.UserID,
		CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}
