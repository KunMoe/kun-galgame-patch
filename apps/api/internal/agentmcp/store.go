package agentmcp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	galgameClient "kun-galgame-patch-api/internal/galgame/client"
	"kun-galgame-patch-api/internal/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/patch/model"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/utils"

	"gorm.io/gorm"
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
	DB      *gorm.DB
	Catalog *galgameClient.Client
}

var galgameOrder = map[string]string{
	"updated":   "resource_update_time DESC",
	"downloads": "download DESC",
	"views":     "view DESC",
	"favorites": "favorite_count DESC",
	"newest":    "release_date DESC NULLS LAST",
}

var resourceOrder = map[string]string{
	"updated":   "patch_resource.update_time DESC",
	"downloads": "patch_resource.download DESC",
	"likes":     "patch_resource.like_count DESC",
}

// The values land inside a jsonb literal, so only vocabulary keys may reach
// here; the tools check them first.
func scopeVocab(q *gorm.DB, f Filter, prefix string) *gorm.DB {
	for _, c := range [][2]string{{"type", f.Type}, {"language", f.Language}, {"platform", f.Platform}} {
		if c[1] != "" {
			q = q.Where(prefix+c[0]+" @> ?", fmt.Sprintf(`["%s"]`, c[1]))
		}
	}
	return q
}

func (s *DBStore) nameMatches(ctx context.Context, q, contentLimit string) ([]int, error) {
	return s.Catalog.SearchGalgameIDs(ctx, q, contentLimit, nameMatches, catalogv2.TagExclusion{})
}

func (s *DBStore) Galgames(ctx context.Context, f Filter) ([]Galgame, int64, error) {
	base := s.DB.WithContext(ctx).Model(&patchModel.Patch{}).Where("resource_count > 0")
	base = utils.ScopeListablePatches(scopeVocab(base, f, ""), f.ContentLimit)
	ids := f.IDs
	if q := strings.TrimSpace(f.Query); q != "" {
		matched, err := s.nameMatches(ctx, q, f.ContentLimit)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) > 0 {
			matched = slices.DeleteFunc(matched, func(id int) bool { return !slices.Contains(ids, id) })
		}
		ids = matched
		if len(ids) == 0 {
			return nil, 0, nil
		}
	}
	if len(ids) > 0 {
		base = base.Where("patch.id IN ?", ids)
	}
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order, sorted := galgameOrder[f.Sort]
	if !sorted && len(ids) == 0 {
		order, sorted = galgameOrder["updated"], true
	}
	var rows []patchModel.Patch
	q := base.Session(&gorm.Session{})
	if sorted {
		q = q.Order(order).Order("id DESC").Limit(f.Limit)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	if !sorted {
		slices.SortStableFunc(rows, func(a, b patchModel.Patch) int {
			return slices.Index(ids, a.ID) - slices.Index(ids, b.ID)
		})
		rows = rows[:min(len(rows), f.Limit)]
	}
	return s.hydrate(ctx, rows, f.ContentLimit), total, nil
}

func (s *DBStore) Galgame(ctx context.Context, id int, contentLimit string) (*Galgame, []Resource, error) {
	var rows []patchModel.Patch
	q := utils.ScopeListablePatches(s.DB.WithContext(ctx).Model(&patchModel.Patch{}).Where("patch.id = ?", id), contentLimit)
	if err := q.Limit(1).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	works := s.hydrate(ctx, rows, contentLimit)
	if len(works) == 0 {
		return nil, nil, nil
	}
	var resources []patchModel.PatchResource
	if err := s.DB.WithContext(ctx).Where("galgame_id = ? AND status = 0", id).
		Order("update_time DESC, id DESC").Find(&resources).Error; err != nil {
		return nil, nil, err
	}
	g := works[0]
	out := make([]Resource, len(resources))
	for i := range resources {
		out[i] = toResource(resources[i], &g)
	}
	return &g, out, nil
}

func (s *DBStore) Resources(ctx context.Context, f Filter) ([]Resource, int64, error) {
	base := s.DB.WithContext(ctx).Model(&patchModel.PatchResource{}).
		Joins("JOIN patch ON patch.id = patch_resource.galgame_id").
		Where("patch_resource.status = 0")
	base = utils.ScopeListablePatches(scopeVocab(base, f, "patch_resource."), f.ContentLimit)
	if len(f.IDs) > 0 {
		base = base.Where("patch_resource.galgame_id IN ?", f.IDs)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		ids, err := s.nameMatches(ctx, q, f.ContentLimit)
		if err != nil {
			return nil, 0, err
		}
		like := "%" + q + "%"
		match := s.DB.Where("patch_resource.name ILIKE ? OR patch_resource.model_name ILIKE ? OR patch_resource.localization_group_name ILIKE ?", like, like, like)
		if len(ids) > 0 {
			match = match.Or("patch_resource.galgame_id IN ?", ids)
		}
		base = base.Where(match)
	}
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order, ok := resourceOrder[f.Sort]
	if !ok {
		order = resourceOrder["updated"]
	}
	var rows []patchModel.PatchResource
	if err := base.Session(&gorm.Session{}).Select("patch_resource.*").Order(order).Order("patch_resource.id DESC").
		Limit(f.Limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	gids := make([]int, 0, len(rows))
	for _, r := range rows {
		if !slices.Contains(gids, r.GalgameID) {
			gids = append(gids, r.GalgameID)
		}
	}
	var patches []patchModel.Patch
	if len(gids) > 0 {
		if err := s.DB.WithContext(ctx).Where("id IN ?", gids).Find(&patches).Error; err != nil {
			return nil, 0, err
		}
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
