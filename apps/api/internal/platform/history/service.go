package history

import (
	"context"
	"errors"
	"time"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/upstream"
)

const pageSize = 24

var errBadCursor = errors.New("history: bad cursor")

type Catalog interface {
	BrowsingHistoryPrivacy(ctx context.Context, accessToken string) (catalogv2.BrowsingHistoryPrivacy, error)
	SetBrowsingHistory(ctx context.Context, accessToken string, on bool) (catalogv2.BrowsingHistoryPrivacy, error)
	MyWorkViews(ctx context.Context, accessToken, contentLimit, cursor string, limit int) (catalogv2.WorkViewPage, error)
	RecordWorkView(ctx context.Context, accessToken string, workID int64) error
	ClearMyHistory(ctx context.Context, accessToken string, allApps bool) error
}

type Works interface {
	GalgameCardBatch(ctx context.Context, ids []int, contentLimit string) ([]galgameClient.GalgameBrief, error)
}

type PatchRows interface {
	PatchMap(ctx context.Context, ids []int) (map[int]patchModel.Patch, error)
}

type ResourceCards interface {
	ResourceCards(ctx context.Context, ids []int, contentLimit string) ([]patchModel.PatchResource, error)
}

type Service struct {
	store     *Store
	catalog   Catalog
	works     Works
	patches   PatchRows
	resources ResourceCards
	now       func() time.Time
}

func NewService(store *Store, catalog Catalog, works Works, patches PatchRows, resources ResourceCards) *Service {
	return &Service{store: store, catalog: catalog, works: works, patches: patches, resources: resources, now: time.Now}
}

type WorkItem struct {
	enricher.GalgameCard
	ViewedAt string `json:"viewed_at"`
}

type ResourceItem struct {
	patchModel.PatchResource
	ViewedAt time.Time `json:"viewed_at"`
}

type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor"`
}

func (s *Service) Enabled(ctx context.Context, accessToken string) (bool, error) {
	p, err := s.catalog.BrowsingHistoryPrivacy(ctx, accessToken)
	return !p.Off(), err
}

// SetEnabled writes the central switch, which every NextMoe site follows, and
// applies it here at once instead of waiting for the feed to bring it back.
func (s *Service) SetEnabled(ctx context.Context, userID int, accessToken string, on bool) (bool, error) {
	p, err := s.catalog.SetBrowsingHistory(ctx, accessToken, on)
	if err != nil {
		return false, err
	}
	if err := s.store.SetSwitch(ctx, userID, p, s.now()); err != nil {
		return false, err
	}
	return !p.Off(), nil
}

func (s *Service) Works(ctx context.Context, accessToken, contentLimit, cursor string) (Page[WorkItem], error) {
	out := Page[WorkItem]{Items: []WorkItem{}}
	page, err := s.catalog.MyWorkViews(ctx, accessToken, catalogContentLimit(contentLimit), cursor, pageSize)
	if err != nil || len(page.Items) == 0 {
		return out, err
	}
	out.NextCursor = page.NextCursor
	ids := make([]int, 0, len(page.Items))
	for _, v := range page.Items {
		ids = append(ids, int(v.WorkID))
	}
	briefs, err := s.works.GalgameCardBatch(ctx, ids, contentLimit)
	if err != nil {
		return out, err
	}
	local, err := s.patches.PatchMap(ctx, ids)
	if err != nil {
		return out, err
	}
	byID := make(map[int]*galgameClient.GalgameBrief, len(briefs))
	for i := range briefs {
		byID[briefs[i].ID] = &briefs[i]
	}
	for _, v := range page.Items {
		brief := byID[int(v.WorkID)]
		if brief == nil {
			continue
		}
		var patch *patchModel.Patch
		if p, ok := local[brief.ID]; ok {
			patch = &p
		}
		out.Items = append(out.Items, WorkItem{
			GalgameCard: enricher.CardFromBriefAndPatch(brief, patch),
			ViewedAt:    v.LastViewedAt,
		})
	}
	return out, nil
}

// Resources reads the central switch on every render: an account that
// switched off or cleared on another site an instant ago must see nothing
// here, though the feed has not delivered it yet.
func (s *Service) Resources(ctx context.Context, userID int, accessToken, contentLimit, cursor string) (Page[ResourceItem], error) {
	out := Page[ResourceItem]{Items: []ResourceItem{}}
	p, err := s.catalog.BrowsingHistoryPrivacy(ctx, accessToken)
	if err != nil || p.Off() {
		return out, err
	}
	since := s.now().Add(-retention)
	if p.ClearedAt != nil && p.ClearedAt.After(since) {
		since = *p.ClearedAt
	}
	views, next, err := s.store.ResourceViews(ctx, userID, since, cursor, pageSize)
	if err != nil || len(views) == 0 {
		return out, err
	}
	out.NextCursor = next
	ids := make([]int, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.ResourceID)
	}
	rows, err := s.resources.ResourceCards(ctx, ids, contentLimit)
	if err != nil {
		return out, err
	}
	byID := make(map[int]*patchModel.PatchResource, len(rows))
	for i := range rows {
		byID[rows[i].ID] = &rows[i]
	}
	for _, v := range views {
		if r := byID[v.ResourceID]; r != nil {
			out.Items = append(out.Items, ResourceItem{PatchResource: *r, ViewedAt: v.LastViewedAt})
		}
	}
	return out, nil
}

// RecordWork treats a work that is no longer live as recorded: the reader has
// nothing to retry.
func (s *Service) RecordWork(ctx context.Context, accessToken string, workID int64) error {
	err := s.catalog.RecordWorkView(ctx, accessToken, workID)
	if upstream.KindOf(err) == upstream.NotFound {
		return nil
	}
	return err
}

func (s *Service) RecordResource(ctx context.Context, userID, resourceID int) error {
	return s.store.RecordResource(ctx, userID, resourceID, s.now())
}

func (s *Service) Clear(ctx context.Context, userID int, accessToken string, allApps bool) error {
	if err := s.store.ClearUser(ctx, userID); err != nil {
		return err
	}
	return s.catalog.ClearMyHistory(ctx, accessToken, allApps)
}

func catalogContentLimit(cl string) string {
	switch cl {
	case "sfw", "nsfw":
		return cl
	}
	return ""
}
