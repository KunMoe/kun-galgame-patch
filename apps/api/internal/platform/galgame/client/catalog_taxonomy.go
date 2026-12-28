package client

import (
	"context"
	"strconv"

	"kun-galgame-patch-api/pkg/catalogv2"
)

// MemberQuery is the window on the works under a tag, company or series.
type MemberQuery struct {
	Page         int
	Limit        int
	ContentLimit string
	Exclude      catalogv2.TagExclusion
}

type Members struct {
	Items []GalgameBrief
	Total int64
}

type TagDetail struct {
	ID              int64       `json:"id"`
	Name            string      `json:"name"`
	Aliases         []string    `json:"aliases"`
	Category        string      `json:"category"`
	Sexual          bool        `json:"sexual"`
	Description     string      `json:"description"`
	GalgameCount    int         `json:"galgame_count"`
	Tier            string      `json:"tier"`
	Kind            string      `json:"kind"`
	DescendantCount int         `json:"descendant_count"`
	Parents         []TagRef    `json:"parents"`
	Ancestors       []TagNode   `json:"ancestors"`
	Subtags         []TagSubtag `json:"subtags"`
}

type SeriesDetail struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	GalgameCount int    `json:"galgame_count"`
	// True whenever any member sits behind the r18 gate, counted before the
	// reader's own gate narrows the list — so the page can say why an SFW
	// reader is looking at fewer works than the series has.
	HasNSFW bool `json:"has_nsfw"`
}

type CompanyDetail struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Aliases      []string `json:"aliases"`
	Category     string   `json:"category"`
	Lang         string   `json:"lang"`
	Link         string   `json:"link"`
	Description  string   `json:"description"`
	GalgameCount int      `json:"galgame_count"`
	// Split of galgame_count: works attributed to this company directly, and
	// works it only reaches through an imprint or subsidiary.
	OwnCount     int    `json:"own_galgame_count"`
	ImprintCount int    `json:"imprint_galgame_count"`
	LogoHash     string `json:"logo_hash"`
}

type catalogIntroRow struct {
	Lang    string `json:"lang"`
	Intro   string `json:"intro"`
	Source  string `json:"source"`
	Machine bool   `json:"machine"`
}

type catalogEntityLink struct {
	Source     string `json:"source"`
	URL        string `json:"url"`
	IsIdentity bool   `json:"is_identity"`
}

// Catalog wave 209 turned aliases[] from []string into these rows. Decoding
// them into the old []string failed the whole request, so every label that had
// an alias answered 50000 "调用 Galgame 资料库失败" — 35 of 60 sampled ids.
// The fake in catalog_fake_test.go still served flat strings, so the suite
// stayed green through it.
type catalogAlias struct {
	Value   string `json:"value"`
	Lang    string `json:"lang"`
	Kind    string `json:"kind"`
	Machine bool   `json:"machine"`
}

func aliasValues(rows []catalogAlias) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.Value != "" {
			out = append(out, r.Value)
		}
	}
	return out
}

func preferredIntro(rows []catalogIntroRow) string {
	order := []string{"zh-cn", "ja-jp", "en-us"}
	byKey := make(map[string]string, len(rows))
	for _, r := range rows {
		k := productLangFromCatalog(r.Lang)
		if _, taken := byKey[k]; !taken {
			byKey[k] = r.Intro
		}
	}
	for _, k := range order {
		if v := byKey[k]; v != "" {
			return v
		}
	}
	for _, r := range rows {
		if r.Intro != "" {
			return r.Intro
		}
	}
	return ""
}

func (c *Client) TagPage(ctx context.Context, id int64, q MemberQuery) (*TagDetail, *Members, error) {
	rec, err := c.v2.GetTag(ctx, id, true)
	if err != nil {
		return nil, nil, err
	}
	members, err := c.taxonomyMembers(ctx, "tag_id", id, q)
	if err != nil {
		return nil, nil, err
	}
	tid, _ := rec.IntID()
	hideSexual := gateFor(q.ContentLimit).contentLimit == "sfw"
	return &TagDetail{
		ID:              tid,
		Name:            rec.DisplayName,
		Aliases:         []string{},
		Category:        tagCategoryFor(rec.IsSexual),
		Sexual:          rec.IsSexual,
		Description:     preferredIntro(introRowsFrom(rec.Intros)),
		GalgameCount:    int(members.Total),
		Tier:            rec.Tier,
		Kind:            rec.TagKind,
		DescendantCount: rec.DescendantCount,
		Parents:         tagRefs(rec.Parents, hideSexual),
		Ancestors:       tagNodes(rec.Ancestors),
		Subtags:         c.subtags(ctx, rec.Children, hideSexual),
	}, members, nil
}

func (c *Client) SeriesPage(ctx context.Context, id int64, q MemberQuery) (*SeriesDetail, *Members, error) {
	rec, err := c.v2.GetSeries(ctx, id, true)
	if err != nil {
		return nil, nil, err
	}
	members, err := c.taxonomyMembers(ctx, "series_id", id, q)
	if err != nil {
		return nil, nil, err
	}
	sid, _ := rec.IntID()
	return &SeriesDetail{
		ID:           int(sid),
		Name:         rec.DisplayName,
		Description:  preferredIntro(introRowsFrom(rec.Intros)),
		GalgameCount: int(members.Total),
		HasNSFW:      rec.HasNSFW,
	}, members, nil
}

func (c *Client) CompanyPage(ctx context.Context, id int64, q MemberQuery) (*CompanyDetail, *Members, error) {
	rec, err := c.v2.GetCompany(ctx, id, true)
	if err != nil {
		return nil, nil, err
	}
	roster, err := c.companyMembers(ctx, id, q)
	if err != nil {
		return nil, nil, err
	}
	cid, _ := rec.IntID()
	return &CompanyDetail{
		ID:           cid,
		Name:         rec.DisplayName,
		Aliases:      aliasValues(aliasRowsFrom(rec.Aliases)),
		Category:     rec.CompanyKind,
		Lang:         productLangFromCatalog(strOrEmpty(rec.Lang)),
		Link:         officialLink(linkRowsFrom(rec.Links)),
		Description:  preferredIntro(introRowsFrom(rec.Intros)),
		LogoHash:     imageHash(rec.Logo),
		GalgameCount: int(roster.total),
		OwnCount:     int(roster.own),
		ImprintCount: int(roster.imprint),
	}, &Members{Items: roster.members, Total: roster.total}, nil
}

const taxonomyMemberSort = "released_desc"

func (c *Client) taxonomyMembers(ctx context.Context, filterKey string, id int64, q MemberQuery) (*Members, error) {
	gate := gateFor(q.ContentLimit)
	query := catalogv2.WorksQuery{
		Sort: taxonomyMemberSort, Page: q.Page, Limit: q.Limit, NSFW: true,
		Include: listCardInclude, IncludeTotal: true,
		Facets: []string{"olang"}, ContentLimit: gate.contentLimit, Exclude: q.Exclude,
	}
	switch filterKey {
	case "tag_id":
		query.TagIDs = strconv.FormatInt(id, 10)
	case "company_id":
		query.CompanyID = id
	case "series_id":
		query.SeriesID = id
	}
	data, err := c.v2.ListWorks(ctx, query)
	if err != nil {
		return nil, err
	}
	out := make([]GalgameBrief, 0, len(data.Items))
	for i := range data.Items {
		it := workToListItem(data.Items[i])
		if !it.ClaimedBy.renderable() || int(it.ID) == 0 {
			continue
		}
		b := catalogItemToBrief(&it)
		b.Facet = facetOf(data.Items[i], gate.contentLimit != "sfw")
		out = append(out, b)
	}
	return &Members{Items: out, Total: data.Count()}, nil
}

// Spec 2.52.0 lists the company's own vndb / bangumi pages first, as
// is_identity; read by position, they became its 官网.
func officialLink(links []catalogEntityLink) string {
	for _, l := range links {
		if !l.IsIdentity {
			return l.URL
		}
	}
	return ""
}
