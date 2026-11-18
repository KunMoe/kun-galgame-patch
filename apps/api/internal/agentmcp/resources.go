package agentmcp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var resourceSortLabels = map[string]string{"updated": "更新时间", "downloads": "下载量", "likes": "点赞数"}

func searchResourcesTool() *mcp.Tool {
	schema, err := jsonschema.For[searchInput](nil)
	if err != nil {
		panic(err)
	}
	p := schema.Properties
	describeFilters(p)
	p["q"].Description = "关键词：匹配补丁名、AI 模型名（如 Sakura、Claude、GPT）、汉化组名，以及名字含这个词的作品的补丁。不填就按其他条件列出本站补丁。"
	for _, k := range []string{"updated", "downloads", "likes"} {
		p["sort"].Enum = append(p["sort"].Enum, k)
	}
	p["sort"].Description = "排序。updated=最近更新（默认），downloads=下载最多，likes=点赞最多。"
	return &mcp.Tool{
		Name:  "search_resources",
		Title: "搜索鲲 Galgame 补丁的补丁资源",
		Description: "按单个补丁搜索鲲 Galgame 补丁（本站）的补丁资源，可以按关键词、补丁类型、语言、平台筛选。" +
			"用户问「最近更新了哪些汉化补丁」「下载最多的 AI 翻译补丁」「某个汉化组 / 某个 AI 模型做的补丁」时用它；" +
			"问某一部作品有什么补丁时用 get_galgame。返回每个补丁的作品、类型、语言、平台、大小、下载量和更新时间。下载链接不在这里，请让用户打开资源页面下载。",
		InputSchema: schema,
		Annotations: readOnly(),
	}
}

func (s *server) searchResources(ctx context.Context, req *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, Cards, error) {
	cl, err := s.contentLimit(ctx, req)
	if err != nil {
		return nil, Cards{}, err
	}
	f, err := checkFilters(in, resourceSortLabels)
	if err != nil {
		return nil, Cards{}, err
	}
	f.ContentLimit = cl
	if f.Sort == "" {
		f.Sort = "updated"
	}
	items, total, err := s.Store.Resources(ctx, f)
	if err != nil {
		slog.Error("agent MCP: resource search failed", "error", err)
		return nil, Cards{}, errUnavailable
	}
	line := filterLine(f)
	if len(items) == 0 {
		if line == "" {
			return textResult("本站没有补丁资源。"), Cards{Cards: []Card{}}, nil
		}
		return textResult("筛选：" + line + " — 本站没有符合这些条件的补丁。"), Cards{Cards: []Card{}}, nil
	}
	var b strings.Builder
	if line != "" {
		b.WriteString("筛选：" + line + "\n")
	}
	fmt.Fprintf(&b, "本站符合条件的补丁共 %d 个，按%s排列的前 %d 个：\n", total, resourceSortLabels[f.Sort], len(items))
	cards := make([]Card, len(items))
	for i, r := range items {
		fmt.Fprintf(&b, "%d. %s\n", i+1, resourceLine(r, true))
		cards[i] = resourceCard(r)
	}
	b.WriteString("下载链接、提取码和解压密码不在这里，请让用户打开资源页面下载。")
	return textResult(b.String()), Cards{Cards: cards}, nil
}
