package common

import (
	"encoding/json"
	"io"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/pkg/catalogv2/catalogv2test"
	"kun-galgame-patch-api/pkg/userclient"

	"github.com/gofiber/fiber/v3"
)

// Every dependency is nil on purpose: the guards have to answer before a lane
// touches GORM or the catalog client, so a regression shows up as a panic
// rather than a 500 nobody reads.
func newSearchTestApp() *fiber.App {
	h := NewHandler(nil, nil, nil, nil, nil, nil, nil)
	app := fiber.New()
	app.Get("/search", h.SiteSearch)
	app.Get("/search/overview", h.SiteSearchOverview)
	app.Get("/search/quick", h.SiteSearchQuick)
	app.Get("/search/entity", h.SiteSearchEntity)
	app.Get("/search/entity/resolve", h.SiteSearchEntityResolve)
	return app
}

func assertSearchBadRequest(t *testing.T, app *fiber.App, url, want string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "http://localhost"+url, nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body=%s)", resp.StatusCode, body)
	}
	if want != "" && !strings.Contains(string(body), want) {
		t.Errorf("body = %s, want it to contain %q", body, want)
	}
}

// `required` only rejects the empty string, so a query of nothing but spaces
// reaches the lanes as a keyword list of length zero — and the resource lane
// would then ILIKE nothing while holding a nil *pgxpool.Pool.
func TestSiteSearchRejectsWhitespaceOnlyKeywords(t *testing.T) {
	app := newSearchTestApp()
	for _, url := range []string{
		"/search?keywords=%20%20&type=galgame&page=1&limit=12",
		"/search?keywords=%20%20&type=resource&page=1&limit=12",
		"/search?keywords=%20%20&type=user&page=1&limit=12",
		"/search/overview?keywords=%20%20",
		"/search/quick?keywords=%20%20",
		"/search/entity?keywords=%20%20&page=1&limit=8",
	} {
		t.Run(url, func(t *testing.T) {
			assertSearchBadRequest(t, app, url, "搜索关键词不能为空")
		})
	}
}

func TestSiteSearchRejectsAnUnknownType(t *testing.T) {
	assertSearchBadRequest(t, newSearchTestApp(),
		"/search?keywords=kun&type=topic&page=1&limit=12", "Type")
}

// engine is a catalog family moyu has no page for, so it must not reach the
// lane — a card that cannot be clicked is worse than one that is missing.
func TestSiteSearchEntityRejectsAFamilyWithNoPage(t *testing.T) {
	assertSearchBadRequest(t, newSearchTestApp(),
		"/search/entity?keywords=kun&family=engine&page=1&limit=8", "Family")
}

// Both are closed vocabularies catalog would answer 400 for anyway; refusing
// them here keeps the reason readable and the upstream request unsent.
func TestSiteSearchRejectsUnknownLaneFilters(t *testing.T) {
	app := newSearchTestApp()
	for _, tc := range []struct{ url, want string }{
		{"/search?keywords=kun&type=galgame&page=1&limit=12&sort=rating", "Sort"},
		{"/search?keywords=kun&type=resource&page=1&limit=12&scope=note", "Scope"},
		{"/search/entity/resolve?family=character&ids=1", "Family"},
	} {
		t.Run(tc.url, func(t *testing.T) {
			assertSearchBadRequest(t, app, tc.url, tc.want)
		})
	}
}

// The box allows 107 runes and OAuth's /users/search refuses past 50, so a long
// keyword was a 500 on the 用户 tab.
func TestSiteSearchUserLaneTakesAKeywordLongerThanOAuthAllows(t *testing.T) {
	h := NewHandler(nil, nil, nil, nil, userclient.NewMock(t, nil), nil, nil)
	app := fiber.New()
	app.Get("/search", h.SiteSearch)

	keyword := url.QueryEscape(strings.Repeat("萌", 60))
	req, _ := http.NewRequest(http.MethodGet,
		"http://localhost/search?type=user&page=1&limit=12&keywords="+keyword, nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200 (body=%s)", resp.StatusCode, body)
	}
}

func TestParseSearchIDsDropsWhatCatalogCannotUse(t *testing.T) {
	got := parseSearchIDs(" 78 ,78, 0, -3, abc,1093,")
	if len(got) != 2 || got[0] != 78 || got[1] != 1093 {
		t.Fatalf("parseSearchIDs = %v, want [78 1093]", got)
	}
}

func TestSearchKeywordsSplitsOnTheSpaceChineseKeyboardsType(t *testing.T) {
	// U+3000, what a full-width IME emits for the space bar. strings.Fields
	// splits on it because unicode.IsSpace does; a hand-rolled strings.Split on
	// " " would hand the whole phrase over as one keyword.
	got := searchKeywords("　汉化　补丁　")
	if len(got) != 2 || got[0] != "汉化" || got[1] != "补丁" {
		t.Fatalf("searchKeywords = %q, want [汉化 补丁]", got)
	}
}

type paletteCatalog struct {
	mu          sync.Mutex
	searches    []url.Values
	companyDown bool
}

func (f *paletteCatalog) server(t *testing.T) *httptest.Server {
	t.Helper()
	company, err := os.ReadFile("../galgame/client/testdata/catalog_company_detail_prod.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/catalog/search":
			f.mu.Lock()
			f.searches = append(f.searches, r.URL.Query())
			f.mu.Unlock()
			if f.companyDown {
				catalogv2test.Problem(w, r, "SERVICE_UNAVAILABLE", "", nil)
				return
			}
			_, _ = w.Write([]byte(`{"object":"list","items":[{"object":"search_result","target_object":"company","id":"1",` +
				`"display_name":"ブロッコリー","latin":null,"localized":{"ja":{"value":"株式会社ブロッコリー","is_machine":false}},` +
				`"sources":["vndb"],"content_rating":null,"tier":null,"tag_kind":null,"is_sexual":null,"trait_path":null}],"total":1}`))
		case "/v2/catalog/companies":
			_, _ = w.Write([]byte(`{"object":"list","items":[` + string(company) + `],"missing":[]}`))
		case "/v2/catalog/works":
			_, _ = w.Write([]byte(`{"object":"list","items":[],"total":3}`))
		default:
			_, _ = w.Write([]byte(`{"object":"list","items":[],"total":0}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func paletteSearch(t *testing.T, cat *paletteCatalog) searchLanes {
	t.Helper()
	db, _ := recordingDB(t)
	h := NewHandler(db, patchRepo.New(db), galgameClient.NewWithKey(cat.server(t).URL, "nm_test_key"), nil, nil, nil, noComments{})
	app := fiber.New()
	app.Get("/search/quick", h.SiteSearchQuick)

	status, body := get(t, app, "/search/quick?keywords=broccoli")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	var res struct {
		Data searchLanes `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	return res.Data
}

func TestThePaletteFindsACompanyInOneCatalogSearch(t *testing.T) {
	cat := &paletteCatalog{}
	lanes := paletteSearch(t, cat)

	if len(cat.searches) != 1 || cat.searches[0].Get("object") != "company" ||
		cat.searches[0].Get("limit") != strconv.Itoa(searchQuickLimit) {
		t.Fatalf("catalog searches = %v, want one company search of %d", cat.searches, searchQuickLimit)
	}
	if len(lanes.Entities) != 1 || lanes.Entities[0].Family != galgameClient.EntityFamilyCompany {
		t.Fatalf("entities = %+v, want the company group alone", lanes.Entities)
	}
	group := lanes.Entities[0]
	if group.Total != 1 || lanes.Totals.Entity != 1 || len(group.Items) != 1 {
		t.Fatalf("company group = %+v, totals = %+v", group, lanes.Totals)
	}
	if item := group.Items[0]; item.ID != 1 || item.WorkCount != 9 || item.ImageHash == "" {
		t.Errorf("company = %+v, want id 1 with its logo and 9 works", item)
	}
}

func TestAFailedCompanySearchLeavesTheOtherPaletteLanes(t *testing.T) {
	lanes := paletteSearch(t, &paletteCatalog{companyDown: true})

	if len(lanes.Entities) != 0 {
		t.Errorf("entities = %+v, want none", lanes.Entities)
	}
	if lanes.Totals.Galgame != 3 {
		t.Errorf("galgame total = %d, want the 3 catalog answered", lanes.Totals.Galgame)
	}
}
