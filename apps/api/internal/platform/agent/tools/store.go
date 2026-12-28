package tools

import (
	"context"
	"slices"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/catalogv2"
)

type Galgame struct {
	ID              int
	Title           string
	Aliases         []string
	Cover           string
	ContentLimit    string
	ReleaseDate     string
	Types           []string
	Languages       []string
	Platforms       []string
	Resources       int
	Downloads       int
	ResourceUpdated time.Time
}

type Resource struct {
	ID           int
	GalgameID    int
	Galgame      string
	Cover        string
	ContentLimit string
	Name         string
	ModelName    string
	Group        string
	Size         string
	Note         string
	Types        []string
	Languages    []string
	Platforms    []string
	Hosted       bool
	Downloads    int
	Updated      time.Time
}

type Filter struct {
	Query        string
	IDs          []int
	Type         string
	Language     string
	Platform     string
	Sort         string
	Limit        int
	ContentLimit string
}

type Store interface {
	Galgames(ctx context.Context, f Filter) ([]Galgame, int64, error)
	Galgame(ctx context.Context, id int, contentLimit string) (*Galgame, []Resource, error)
	Resources(ctx context.Context, f Filter) ([]Resource, int64, error)
}

const nameMatches = 60

type DBStore struct {
	Patches *patchRepo.PatchRepository
	Catalog *galgameClient.Client
}

var galgameOrder = map[string]patchRepo.Order{
	"updated":   `patch.resource_update_time DESC, patch.id DESC`,
	"downloads": `patch.download DESC, patch.id DESC`,
	"views":     `patch.view DESC, patch.id DESC`,
	"favorites": `patch.favorite_count DESC, patch.id DESC`,
	"newest":    `patch.release_date DESC NULLS LAST, patch.id DESC`,
}

var resourceOrder = map[string]patchRepo.Order{
	"updated":   `patch_resource.update_time DESC, patch_resource.id DESC`,
	"downloads": `patch_resource.download DESC, patch_resource.id DESC`,
	"likes":     `patch_resource.like_count DESC, patch_resource.id DESC`,
}

func whereVocab(w *database.Where, table string, f Filter) {
	for column, value := range map[string]string{"type": f.Type, "language": f.Language, "platform": f.Platform} {
		if value != "" {
			patchRepo.WhereAnyOf(w, table+"."+column, []string{value})
		}
	}
}

func (s *DBStore) nameMatches(ctx context.Context, q, contentLimit string) ([]int, error) {
	return s.Catalog.SearchGalgameIDs(ctx, q, contentLimit, nameMatches, catalogv2.TagExclusion{})
}

func (s *DBStore) Galgames(ctx context.Context, f Filter) ([]Galgame, int64, error) {
	ids := f.IDs
	if f.Query != "" {
		matched, err := s.nameMatches(ctx, f.Query, f.ContentLimit)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) > 0 {
			matched = slices.DeleteFunc(matched, func(id int) bool { return !slices.Contains(ids, id) })
		}
		if ids = matched; len(ids) == 0 {
			return nil, 0, nil
		}
	}

	var w database.Where
	w.And(`patch.resource_count > 0`)
	whereVocab(&w, "patch", f)
	patchRepo.WhereListable(&w, f.ContentLimit)
	if len(ids) > 0 {
		w.And(`patch.id = ANY(?::int[])`, ids)
	}

	order, sorted := galgameOrder[f.Sort]
	if !sorted && len(ids) == 0 {
		order, sorted = galgameOrder["updated"], true
	}
	if sorted {
		rows, total, err := s.Patches.PagePatches(ctx, w, order, 0, f.Limit)
		if err != nil {
			return nil, 0, err
		}
		return s.hydrate(ctx, rows, f.ContentLimit), total, nil
	}

	// The ids are in the order that was asked for, and there are few of them.
	rows, err := s.Patches.QueryPatches(ctx, w, `patch.id`, 0, 0)
	if err != nil {
		return nil, 0, err
	}
	slices.SortFunc(rows, func(a, b patchModel.Patch) int {
		return slices.Index(ids, a.ID) - slices.Index(ids, b.ID)
	})
	return s.hydrate(ctx, rows[:min(len(rows), f.Limit)], f.ContentLimit), int64(len(rows)), nil
}

func (s *DBStore) Galgame(ctx context.Context, id int, contentLimit string) (*Galgame, []Resource, error) {
	var page database.Where
	page.And(`patch.id = ?`, id)
	patchRepo.WhereListable(&page, contentLimit)
	rows, err := s.Patches.QueryPatches(ctx, page, `patch.id`, 0, 1)
	if err != nil {
		return nil, nil, err
	}
	works := s.hydrate(ctx, rows, contentLimit)
	if len(works) == 0 {
		return nil, nil, nil
	}

	var public database.Where
	public.And(`patch_resource.galgame_id = ? AND patch_resource.status = 0`, id)
	resources, err := s.Patches.QueryResources(ctx, public, resourceOrder["updated"], 0, 0)
	if err != nil {
		return nil, nil, err
	}
	out := make([]Resource, len(resources))
	for i := range resources {
		out[i] = toResource(resources[i], &works[0])
	}
	return &works[0], out, nil
}

func (s *DBStore) Resources(ctx context.Context, f Filter) ([]Resource, int64, error) {
	var w database.Where
	w.And(`patch_resource.status = 0`)
	whereVocab(&w, "patch_resource", f)
	patchRepo.WhereListable(&w, f.ContentLimit)
	if len(f.IDs) > 0 {
		w.And(`patch_resource.galgame_id = ANY(?::int[])`, f.IDs)
	}
	if f.Query != "" {
		ids, err := s.nameMatches(ctx, f.Query, f.ContentLimit)
		if err != nil {
			return nil, 0, err
		}
		like := "%" + f.Query + "%"
		w.And(`patch_resource.name ILIKE ? OR patch_resource.model_name ILIKE ?
			OR patch_resource.localization_group_name ILIKE ? OR patch_resource.galgame_id = ANY(?::int[])`,
			like, like, like, ids)
	}
	rows, total, err := s.Patches.PageResources(ctx, w, resourceOrder[f.Sort], 0, f.Limit)
	if err != nil {
		return nil, 0, err
	}

	gids := make([]int, 0, len(rows))
	for _, r := range rows {
		if !slices.Contains(gids, r.GalgameID) {
			gids = append(gids, r.GalgameID)
		}
	}
	var pages database.Where
	pages.And(`patch.id = ANY(?::int[])`, gids)
	patches, err := s.Patches.QueryPatches(ctx, pages, `patch.id`, 0, 0)
	if err != nil {
		return nil, 0, err
	}
	works := map[int]*Galgame{}
	hydrated := s.hydrate(ctx, patches, f.ContentLimit)
	for i := range hydrated {
		works[hydrated[i].ID] = &hydrated[i]
	}
	out := make([]Resource, 0, len(rows))
	for _, r := range rows {
		// patch.content_limit is only a pre-filter; catalog's gate at hydrate time decides.
		if g, ok := works[r.GalgameID]; ok {
			out = append(out, toResource(r, g))
		}
	}
	return out, total, nil
}

func (s *DBStore) hydrate(ctx context.Context, rows []patchModel.Patch, contentLimit string) []Galgame {
	cards := enricher.EnrichPatches(ctx, s.Catalog, nil, rows, contentLimit)
	out := make([]Galgame, 0, len(cards))
	for _, c := range cards {
		if c.Galgame == nil {
			continue
		}
		g := Galgame{
			ID: c.ID, Title: c.Galgame.PreferredName(), Aliases: aliases(c.Galgame), Cover: c.Banner,
			ContentLimit: c.ContentLimit, Types: c.Type, Languages: c.Language, Platforms: c.Platform,
			Resources: c.Count.Resource, Downloads: c.Download, ResourceUpdated: c.ResourceUpdateTime,
		}
		if c.ReleaseDate != nil {
			g.ReleaseDate = c.ReleaseDate.Format("2006-01-02")
		}
		out = append(out, g)
	}
	return out
}

func aliases(b *galgameClient.GalgameBrief) []string {
	main := b.PreferredName()
	var out []string
	for _, n := range []string{b.NameZhCn, b.NameJaJp, b.NameEnUs, b.NameZhTw} {
		if n = strings.TrimSpace(n); n != "" && n != main && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func toResource(r patchModel.PatchResource, g *Galgame) Resource {
	return Resource{
		ID: r.ID, GalgameID: r.GalgameID, Galgame: g.Title, Cover: g.Cover, ContentLimit: g.ContentLimit,
		Name: r.Name, ModelName: r.ModelName, Group: r.LocalizationGroupName, Size: r.Size, Note: r.Note,
		Types: r.Type, Languages: r.Language, Platforms: r.Platform, Hosted: r.Storage == "s3",
		Downloads: r.Download, Updated: r.UpdateTime,
	}
}
