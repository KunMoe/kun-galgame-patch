package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	authService "kun-galgame-patch-api/internal/platform/auth/service"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeProfiles map[string]authService.OAuthUserInfo

func (f fakeProfiles) GetUserInfo(_ context.Context, token string) (*authService.OAuthUserInfo, error) {
	if p, ok := f[token]; ok {
		return &p, nil
	}
	return nil, errors.New("invalid token")
}

type fakeStore struct {
	galgames  []Galgame
	resources []Resource
	filters   []Filter
	asked     []string
}

func visible(cl, limit string) bool { return cl != "sfw" || limit == "sfw" }

func (f *fakeStore) Galgames(_ context.Context, filter Filter) ([]Galgame, int64, error) {
	f.filters = append(f.filters, filter)
	var out []Galgame
	for _, g := range f.galgames {
		if !visible(filter.ContentLimit, g.ContentLimit) {
			continue
		}
		if filter.Query != "" && !strings.Contains(g.Title, filter.Query) {
			continue
		}
		if filter.Platform != "" && !strings.Contains(strings.Join(g.Platforms, ","), filter.Platform) {
			continue
		}
		if len(filter.IDs) > 0 && !slices.Contains(filter.IDs, g.ID) {
			continue
		}
		out = append(out, g)
	}
	return out, int64(len(out)), nil
}

func (f *fakeStore) Galgame(_ context.Context, id int, contentLimit string) (*Galgame, []Resource, error) {
	f.asked = append(f.asked, contentLimit)
	for _, g := range f.galgames {
		if g.ID == id && visible(contentLimit, g.ContentLimit) {
			var rs []Resource
			for _, r := range f.resources {
				if r.GalgameID == id {
					rs = append(rs, r)
				}
			}
			return &g, rs, nil
		}
	}
	return nil, nil, nil
}

func (f *fakeStore) Resources(_ context.Context, filter Filter) ([]Resource, int64, error) {
	f.filters = append(f.filters, filter)
	var out []Resource
	for _, r := range f.resources {
		if visible(filter.ContentLimit, r.ContentLimit) {
			out = append(out, r)
		}
	}
	return out, int64(len(out)) + 40, nil
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b != "" {
		r.Header.Set("Authorization", "Bearer "+string(b))
	}
	return http.DefaultTransport.RoundTrip(r)
}

type fixture struct {
	url   string
	store *fakeStore
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	updated := time.Date(2026, 10, 1, 4, 0, 0, 0, time.UTC)
	store := &fakeStore{
		galgames: []Galgame{
			{ID: 3032, Title: "千恋＊万花", Aliases: []string{"千恋＊万花 ja"}, Cover: "https://img.example/c.webp", ContentLimit: "sfw",
				ReleaseDate: "2016-07-15", Types: []string{"manual", "save"}, Languages: []string{"zh-Hans"}, Platforms: []string{"windows"},
				Resources: 2, Downloads: 12345, ResourceUpdated: updated},
			{ID: 77, Title: "成人作品", Cover: "http://insecure.example/x.webp", ContentLimit: "nsfw",
				Types: []string{"ai"}, Languages: []string{"zh-Hans"}, Platforms: []string{"windows"}, Resources: 1, Downloads: 9},
		},
		resources: []Resource{
			{ID: 9, GalgameID: 3032, Galgame: "千恋＊万花", ContentLimit: "sfw", Name: "千恋万花 汉化补丁 v1.2", Group: "某汉化组",
				Size: "1.2 GB", Note: "  ## 安装\n\n解压到游戏目录。\n密码见资源页  ", Types: []string{"manual"}, Languages: []string{"zh-Hans"},
				Platforms: []string{"windows"}, Hosted: true, Downloads: 800, Updated: updated},
			{ID: 10, GalgameID: 77, Galgame: "成人作品", ContentLimit: "nsfw", ModelName: "Sakura-14B", Types: []string{"ai"},
				Languages: []string{"zh-Hans"}, Platforms: []string{"windows"}, Downloads: 3, Updated: updated},
		},
	}
	h := Handler(Deps{
		Profiles: fakeProfiles{
			"hide":       {ID: 1, AdultConfirmed: true, NsfwDisplay: "hide"},
			"show":       {ID: 2, AdultConfirmed: true, NsfwDisplay: "show"},
			"blur":       {ID: 3, AdultConfirmed: true, NsfwDisplay: "blur"},
			"unattested": {ID: 4, AdultConfirmed: false, NsfwDisplay: "show"},
		},
		Store: store,
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &fixture{url: srv.URL + Path, store: store}
}

func (f *fixture) call(t *testing.T, token, tool string, args map[string]any) (string, []Card, bool) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: f.url, HTTPClient: &http.Client{Transport: bearer(token)}, MaxRetries: -1, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: a tool failure must be a result, not a protocol error: %v", tool, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	var out Cards
	if res.StructuredContent != nil {
		raw, _ := json.Marshal(res.StructuredContent)
		_ = json.Unmarshal(raw, &out)
	}
	return text.String(), out.Cards, res.IsError
}

func TestListsTheThreeTools(t *testing.T) {
	f := newFixture(t)
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: f.url, HTTPClient: &http.Client{Transport: bearer("show")}, MaxRetries: -1, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if !strings.Contains(session.InitializeResult().Instructions, "search_entities") {
		t.Fatal("the instructions must hand companies and people to the catalog tools")
	}
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("%s is not marked read-only", tool.Name)
		}
	}
	if strings.Join(names, ",") != "get_galgame,search_galgames,search_resources" {
		t.Fatalf("tools = %v", names)
	}
}

func TestRefusesWithoutAUsableToken(t *testing.T) {
	f := newFixture(t)
	for _, token := range []string{"", "forged"} {
		text, cards, isErr := f.call(t, token, "search_galgames", map[string]any{})
		if !isErr || !strings.Contains(text, "重新登录") || len(cards) != 0 {
			t.Fatalf("token %q: isErr=%v text=%q", token, isErr, text)
		}
	}
	if len(f.store.filters) != 0 {
		t.Fatal("the store was read for a refused token")
	}
}

func TestFoldsTheStanceLikeTheWeb(t *testing.T) {
	f := newFixture(t)
	for token, want := range map[string]string{"hide": "sfw", "unattested": "sfw", "blur": "all", "show": "all"} {
		f.call(t, token, "get_galgame", map[string]any{"id": 3032})
		if got := f.store.asked[len(f.store.asked)-1]; got != want {
			t.Fatalf("%s: content limit %q, want %q", token, got, want)
		}
	}
}

func TestSearchGalgamesCardsAndText(t *testing.T) {
	f := newFixture(t)
	text, cards, isErr := f.call(t, "show", "search_galgames", map[string]any{"language": "zh-Hans"})
	if isErr || len(cards) != 2 {
		t.Fatalf("isErr=%v cards=%d text=%q", isErr, len(cards), text)
	}
	got := f.store.filters[0]
	if got.Sort != "updated" || got.Limit != defaultLimit || got.Language != "zh-Hans" || got.ContentLimit != "all" {
		t.Fatalf("filter = %+v", got)
	}
	c := cards[0]
	if c.Kind != "moyu:galgame" || c.ID != "3032" || c.URL != "/galgame/3032" || c.SameAs != "work:3032" || c.ContentLimit != "sfw" {
		t.Fatalf("card = %+v", c)
	}
	if c.Cover != "https://img.example/c.webp" || cards[1].Cover != "" || cards[1].ContentLimit != "nsfw" {
		t.Fatalf("covers: %q / %q", c.Cover, cards[1].Cover)
	}
	for _, want := range []string{"共 2 部", "千恋＊万花（#3032）", "人工翻译补丁、全 CG 存档", "简体中文", "/galgame/3032"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "/patch/") {
		t.Fatal("a /patch/<n> link names a different game")
	}

	_, sfw, _ := f.call(t, "hide", "search_galgames", map[string]any{})
	if len(sfw) != 1 || sfw[0].ID != "3032" {
		t.Fatalf("a hiding reader saw %+v", sfw)
	}
}

func TestSearchGalgamesByNameKeepsRelevanceOrder(t *testing.T) {
	f := newFixture(t)
	f.call(t, "show", "search_galgames", map[string]any{"q": "  千恋  "})
	if got := f.store.filters[0]; got.Query != "千恋" || got.Sort != "" {
		t.Fatalf("filter = %+v", got)
	}
}

func TestSearchGalgamesRefusesUnknownVocabulary(t *testing.T) {
	f := newFixture(t)
	for _, args := range []map[string]any{{"type": "game"}, {"platform": "win"}, {"language": "zh-cn"}, {"sort": "rating"}} {
		if _, _, isErr := f.call(t, "show", "search_galgames", args); !isErr {
			t.Fatalf("%v was accepted", args)
		}
	}
	if len(f.store.filters) != 0 {
		t.Fatal("an unknown value reached the store")
	}
}

func TestNarrowedMissSaysWhichHalfWasMissing(t *testing.T) {
	f := newFixture(t)
	text, cards, isErr := f.call(t, "show", "search_galgames", map[string]any{"q": "千恋", "platform": "ios"})
	if isErr || len(cards) != 1 || !strings.Contains(text, "没有符合") || !strings.Contains(text, "本站有 1 部名字含「千恋」") {
		t.Fatalf("isErr=%v cards=%d text=%q", isErr, len(cards), text)
	}
	text, _, _ = f.call(t, "show", "search_galgames", map[string]any{"q": "不存在"})
	if !strings.Contains(text, "鲲 Galgame 论坛数据工具") {
		t.Fatalf("a plain miss must point at the catalog: %q", text)
	}
}

func TestGetGalgameListsResourcesWithoutSecrets(t *testing.T) {
	f := newFixture(t)
	text, cards, isErr := f.call(t, "show", "get_galgame", map[string]any{"id": 3032})
	if isErr || len(cards) != 1 || cards[0].Kind != "moyu:galgame" {
		t.Fatalf("isErr=%v cards=%+v", isErr, cards)
	}
	for _, want := range []string{"千恋万花 汉化补丁 v1.2（资源 #9）", "汉化组 某汉化组", "大小 1.2 GB", "本站托管下载", "/resource/9", "请让用户打开资源页面下载"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text lacks %q:\n%s", want, text)
		}
	}

	text, cards, isErr = f.call(t, "hide", "get_galgame", map[string]any{"id": 77})
	if isErr || len(cards) != 0 || !strings.Contains(text, "没有 id 为 77") {
		t.Fatalf("hidden work: isErr=%v text=%q", isErr, text)
	}
}

func TestSearchResources(t *testing.T) {
	f := newFixture(t)
	text, cards, isErr := f.call(t, "show", "search_resources", map[string]any{"q": "Sakura", "type": "ai"})
	if isErr || len(cards) != 2 {
		t.Fatalf("isErr=%v cards=%d text=%q", isErr, len(cards), text)
	}
	if got := f.store.filters[0]; got.Sort != "updated" || got.Type != "ai" || got.Query != "Sakura" {
		t.Fatalf("filter = %+v", got)
	}
	if !strings.Contains(text, "AI 模型 Sakura-14B") || !strings.Contains(text, "外部链接下载") || !strings.Contains(text, "共 42 个") {
		t.Fatalf("text:\n%s", text)
	}
	if !strings.Contains(text, "《千恋＊万花》（#3032）的补丁 千恋万花 汉化补丁 v1.2（资源 #9）") {
		t.Fatalf("a resource line must lead with its work:\n%s", text)
	}
	r := cards[0]
	if r.Title != "千恋＊万花" || r.Subtitle != "千恋万花 汉化补丁 v1.2" || r.URL != "/resource/9" ||
		r.Summary != "## 安装 解压到游戏目录。 密码见资源页" || r.SameAs != "" {
		t.Fatalf("resource card = %+v", r)
	}
	if cards[1].Title != "成人作品" || cards[1].Subtitle != "AI 翻译补丁" || cards[1].ContentLimit != "nsfw" {
		t.Fatalf("unnamed resource card = %+v", cards[1])
	}
}

func TestIDsCheckACatalogBatchInOneCall(t *testing.T) {
	f := newFixture(t)
	text, cards, isErr := f.call(t, "show", "search_galgames", map[string]any{"ids": []int{999, 3032}})
	if isErr || len(cards) != 1 || cards[0].ID != "3032" || !strings.Contains(text, "给出的 id 顺序") {
		t.Fatalf("isErr=%v cards=%+v text=%q", isErr, cards, text)
	}
	if got := f.store.filters[0]; got.Sort != "" || !slices.Equal(got.IDs, []int{999, 3032}) {
		t.Fatalf("filter = %+v", got)
	}
	text, _, _ = f.call(t, "show", "search_galgames", map[string]any{"ids": []int{999}})
	if !strings.Contains(text, "限定 1 部作品") || !strings.Contains(text, "没有符合") {
		t.Fatalf("an all-miss batch: %q", text)
	}
	many := make([]int, maxIDs+1)
	for i := range many {
		many[i] = i + 1
	}
	for _, ids := range [][]int{many, {0}} {
		if _, _, isErr := f.call(t, "show", "search_galgames", map[string]any{"ids": ids}); !isErr {
			t.Fatalf("ids %v accepted", ids[:min(len(ids), 3)])
		}
	}
}
