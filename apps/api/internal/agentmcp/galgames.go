package agentmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultLimit = 8
	maxLimit     = 12
	maxQuery     = 100
	maxIDs       = 50
)

var galgameSortLabels = map[string]string{
	"updated": "补丁更新时间", "downloads": "下载量", "views": "浏览量", "favorites": "收藏数", "newest": "发售日期",
}

type searchInput struct {
	Query    string `json:"q,omitempty"`
	IDs      []int  `json:"ids,omitempty"`
	Type     string `json:"type,omitempty"`
	Language string `json:"language,omitempty"`
	Platform string `json:"platform,omitempty"`
	Sort     string `json:"sort,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

type getGalgameInput struct {
	ID int `json:"id"`
}

func describeFilters(p map[string]*jsonschema.Schema) {
	n, ids := maxQuery, maxIDs
	p["q"].MaxLength = &n
	p["ids"].MaxItems = &ids
	p["ids"].Description = "作品 id 列表（资料库工具给出的作品 id，和本站作品 id 是同一个数），只看这些作品，最多 50 个。" +
		"从资料库查到一批作品（某会社、某声优、某标签的作品）后，用它一次查出其中哪些在本站有补丁。"
	for _, k := range typeKeys {
		p["type"].Enum = append(p["type"].Enum, k)
	}
	p["type"].Description = "只要这种补丁。manual=人工翻译补丁（人工汉化），ai=AI 翻译补丁（Sakura、GPT、Claude 等大模型翻译），" +
		"machine_polishing=机翻润色，machine=旧式机翻补丁，save=全 CG 存档，crack=破解（免 CD / 免认证），fix=官方修正补丁，" +
		"mod=魔改，r18=R18 成人内容补丁，decensor=去马赛克，image=修图，other=其它。用户只说「汉化」时不要填，" +
		"人工、AI 和机翻都算汉化；明确说「人工汉化」「AI 翻译」「存档」等时才填。"
	for _, k := range languageKeys {
		p["language"].Enum = append(p["language"].Enum, k)
	}
	p["language"].Description = "只要这种语言的补丁。zh-Hans=简体中文，zh-Hant=繁体中文，ja=日语，en=英语，other=其它。用户问「有没有中文」时用 zh-Hans。"
	for _, k := range platformKeys {
		p["platform"].Enum = append(p["platform"].Enum, k)
	}
	p["platform"].Description = "只要能用在这个平台上的补丁：windows、android、macos、ios、linux、other。电脑 / PC=windows，安卓手机=android，iPhone / iPad=ios。"
	one, top := 1.0, float64(maxLimit)
	p["limit"].Minimum, p["limit"].Maximum = &one, &top
	p["limit"].Default = json.RawMessage(strconv.Itoa(defaultLimit))
	p["limit"].Description = "返回几条，默认 8，最多 12。"
}

func searchGalgamesTool() *mcp.Tool {
	schema, err := jsonschema.For[searchInput](nil)
	if err != nil {
		panic(err)
	}
	p := schema.Properties
	describeFilters(p)
	p["q"].Description = "作品名或名字里的关键词（中文、日文、英文名都能匹配）。只填作品名，会社、人物、标签不要填在这里。不填就按其他条件列出本站作品。"
	for _, k := range []string{"updated", "downloads", "views", "favorites", "newest"} {
		p["sort"].Enum = append(p["sort"].Enum, k)
	}
	p["sort"].Description = "排序。updated=最近更新补丁，downloads=下载最多，views=浏览最多，favorites=收藏最多，newest=最新发售。" +
		"填了 q 或 ids 而不填 sort 时按名字匹配程度或 ids 的顺序排；都不填时默认 updated。"
	return &mcp.Tool{
		Name:  "search_galgames",
		Title: "搜索鲲 Galgame 补丁的作品",
		Description: "搜索鲲 Galgame 补丁（本站）收录、并且至少有一个补丁资源的作品。可以按名字、补丁类型、语言、平台筛选，按补丁更新时间、下载、浏览、收藏或发售日期排序；" +
			"所有条件都可以不填，比如只填 type=ai 就是「本站有 AI 翻译补丁的作品」。" +
			"返回符合条件的总数和每部作品的 id、名字、补丁类型、语言、平台、补丁数、下载量；要看某部作品具体有哪些补丁时再调用 get_galgame。" +
			"转述时照实说：用户问的语言或平台没有补丁就直说没有，不要推测。",
		InputSchema: schema,
		Annotations: readOnly(),
	}
}

func getGalgameTool() *mcp.Tool {
	schema, err := jsonschema.For[getGalgameInput](nil)
	if err != nil {
		panic(err)
	}
	one := 1.0
	schema.Properties["id"].Minimum = &one
	schema.Properties["id"].Description = "作品 id：search_galgames 结果里 # 后的数字、链接 /galgame/<id> 里的数字，或者资料库工具给出的作品 id（两边是同一个数）。"
	return &mcp.Tool{
		Name:  "get_galgame",
		Title: "查看鲲 Galgame 补丁的作品",
		Description: "按 id 读取鲲 Galgame 补丁（本站）的一部作品，以及本站每个补丁资源的名字、类型、语言、平台、AI 模型、汉化组、大小、托管方式、下载量、更新时间和说明摘录。" +
			"用户问某部作品有没有汉化 / 中文补丁、有什么补丁、补丁多大、哪个补丁下载多、能不能在某平台用时都要调用，即使前面的列表里已经出现过它；" +
			"用资料库工具确认了作品后，也用它的 id 调用这里看本站的补丁。只知道名字时先用 search_galgames 的 q 找到 id。" +
			"回答只依据这里列出的补丁，没有的就说没有。下载链接不在这里，请让用户打开资源页面下载。",
		InputSchema: schema,
		Annotations: readOnly(),
	}
}

func checkFilters(in searchInput, sorts map[string]string) (Filter, error) {
	f := Filter{Query: strings.TrimSpace(in.Query), IDs: in.IDs, Type: in.Type, Language: in.Language, Platform: in.Platform, Sort: in.Sort}
	switch {
	case len(f.IDs) > maxIDs:
		return f, fmt.Errorf("ids 最多 %d 个", maxIDs)
	case slices.ContainsFunc(f.IDs, func(id int) bool { return id <= 0 }):
		return f, errors.New("ids 必须是正整数")
	case f.Type != "" && !slices.Contains(typeKeys, f.Type):
		return f, fmt.Errorf("不认识的补丁类型 %q", f.Type)
	case f.Language != "" && !slices.Contains(languageKeys, f.Language):
		return f, fmt.Errorf("不认识的语言 %q", f.Language)
	case f.Platform != "" && !slices.Contains(platformKeys, f.Platform):
		return f, fmt.Errorf("不认识的平台 %q", f.Platform)
	}
	if _, ok := sorts[f.Sort]; f.Sort != "" && !ok {
		return f, fmt.Errorf("不认识的排序 %q", f.Sort)
	}
	f.Limit = in.Limit
	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}
	f.Limit = min(f.Limit, maxLimit)
	return f, nil
}

func filterLine(f Filter) string {
	var parts []string
	if f.Query != "" {
		parts = append(parts, "名字含「"+f.Query+"」")
	}
	if len(f.IDs) > 0 {
		parts = append(parts, fmt.Sprintf("限定 %d 部作品", len(f.IDs)))
	}
	if f.Type != "" {
		parts = append(parts, typeLabels[f.Type])
	}
	if f.Language != "" {
		parts = append(parts, languageLabels[f.Language])
	}
	if f.Platform != "" {
		parts = append(parts, platformLabels[f.Platform])
	}
	return strings.Join(parts, "；")
}

func (s *server) searchGalgames(ctx context.Context, req *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, Cards, error) {
	cl, err := s.contentLimit(ctx, req)
	if err != nil {
		return nil, Cards{}, err
	}
	f, err := checkFilters(in, galgameSortLabels)
	if err != nil {
		return nil, Cards{}, err
	}
	f.ContentLimit = cl
	if f.Sort == "" && f.Query == "" && len(f.IDs) == 0 {
		f.Sort = "updated"
	}
	items, total, err := s.Store.Galgames(ctx, f)
	if err != nil {
		slog.Error("agent MCP: galgame search failed", "error", err)
		return nil, Cards{}, errUnavailable
	}
	if len(items) == 0 {
		return s.noGalgames(ctx, f)
	}
	order := "名字匹配程度"
	if f.Query == "" {
		order = "给出的 id 顺序"
	}
	if f.Sort != "" {
		order = galgameSortLabels[f.Sort]
	}
	var b strings.Builder
	if line := filterLine(f); line != "" {
		b.WriteString("筛选：" + line + "\n")
	}
	fmt.Fprintf(&b, "本站符合条件的作品共 %d 部，按%s排列的前 %d 部：\n", total, order, len(items))
	cards := make([]Card, len(items))
	for i, g := range items {
		fmt.Fprintf(&b, "%d. %s\n", i+1, galgameLine(g))
		cards[i] = galgameCard(g)
	}
	return textResult(strings.TrimRight(b.String(), "\n")), Cards{Cards: cards}, nil
}

// A name narrowed by a type, a language or a platform that finds nothing reads
// to a model as "this site does not have the game" (letmoe, 2026-10-29: 心跳文学部
// had no iOS resource and the answer said the site did not carry it), so the
// name is looked up again on its own and the text says which half was missing.
func (s *server) noGalgames(ctx context.Context, f Filter) (*mcp.CallToolResult, Cards, error) {
	empty := Cards{Cards: []Card{}}
	conditions := filterLine(Filter{Type: f.Type, Language: f.Language, Platform: f.Platform})
	if f.Query == "" {
		return textResult("筛选：" + filterLine(f) + " — 本站没有符合这些条件、并且有补丁的作品。"), empty, nil
	}
	if conditions == "" {
		return textResult("本站没有收录名字与「" + f.Query + "」匹配、并且有补丁的作品。它可能只是还没有人上传补丁：可以用资料库工具确认作品是否存在。"), empty, nil
	}
	items, total, err := s.Store.Galgames(ctx, Filter{Query: f.Query, IDs: f.IDs, Limit: f.Limit, ContentLimit: f.ContentLimit})
	if err != nil {
		slog.Error("agent MCP: galgame search failed", "error", err)
		return nil, empty, errUnavailable
	}
	if len(items) == 0 {
		return textResult("筛选：" + conditions + " — 没有符合的作品。本站也没有名字与「" + f.Query + "」匹配、并且有补丁的作品。"), empty, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "筛选：%s — 没有符合的作品。不加这些条件时，本站有 %d 部名字含「%s」的作品：\n", conditions, total, f.Query)
	cards := make([]Card, len(items))
	for i, g := range items {
		fmt.Fprintf(&b, "%d. %s\n", i+1, galgameLine(g))
		cards[i] = galgameCard(g)
	}
	fmt.Fprintf(&b, "也就是说本站有这些作品的补丁，但没有符合「%s」的补丁。", conditions)
	return textResult(b.String()), Cards{Cards: cards}, nil
}

func (s *server) getGalgame(ctx context.Context, req *mcp.CallToolRequest, in getGalgameInput) (*mcp.CallToolResult, Cards, error) {
	cl, err := s.contentLimit(ctx, req)
	if err != nil {
		return nil, Cards{}, err
	}
	if in.ID <= 0 {
		return nil, Cards{}, errors.New("id 必须是正整数")
	}
	g, resources, err := s.Store.Galgame(ctx, in.ID, cl)
	if err != nil {
		slog.Error("agent MCP: galgame read failed", "id", in.ID, "error", err)
		return nil, Cards{}, errUnavailable
	}
	if g == nil {
		return textResult(fmt.Sprintf("本站没有 id 为 %d 的作品页面（或这位用户看不到它），也就是说本站目前没有它的补丁。", in.ID)), Cards{Cards: []Card{}}, nil
	}
	cards := []Card{galgameCard(*g)}
	for _, r := range resources[:min(len(resources), maxLimit-1)] {
		cards = append(cards, resourceCard(r))
	}
	return textResult(galgameDetail(*g, resources)), Cards{Cards: cards}, nil
}
