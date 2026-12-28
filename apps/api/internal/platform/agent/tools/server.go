// Package tools lends NextMoe's assistant read-only tools over moyu's own
// patches (infra docs/agent/README.md §6). Everything about the works
// themselves -- staff, companies, characters, tags, ratings -- is infra's
// catalog tools' job; these answer only what moyu alone knows.
package tools

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	authService "kun-galgame-patch-api/internal/platform/auth/service"
	"kun-galgame-patch-api/internal/platform/galgame/filter"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const Path = "/mcp"

type Profiles interface {
	GetUserInfo(ctx context.Context, accessToken string) (*authService.OAuthUserInfo, error)
}

type Deps struct {
	Profiles Profiles
	Store    Store
}

type server struct{ Deps }

func Handler(d Deps) http.Handler {
	s := &server{d}
	srv := mcp.NewServer(&mcp.Implementation{Name: "moyu", Title: "鲲 Galgame 补丁", Version: "1"}, &mcp.ServerOptions{
		Instructions: "这些工具查的是鲲 Galgame 补丁（moyu，本站）自己收录的补丁资源：汉化补丁（人工 / AI / 机翻润色 / 机翻）、全 CG 存档、破解、修正、魔改、R18、去马赛克、修图等补丁，以及它们的语言、平台、大小、下载量和更新时间。" +
			"用户问本站有没有某部作品的补丁、有没有中文 / 汉化、某平台能不能用、最近更新了什么补丁、某个汉化组或 AI 模型做的补丁时用这些工具。" +
			"作品的剧情、角色、声优、画师、会社、系列、标签、评分，以及按题材找作品，用鲲 Galgame 论坛数据工具（search_catalog、get_work、search_entities、get_entity、search_tags、browse_works）；" +
			"会社、人物的名字先用 search_entities 确认是谁，不要当作品名填进 search_galgames 的 q。" +
			"确认是哪部作品后，再用 get_galgame 补上本站的补丁情况；从鲲 Galgame 论坛数据查到一批作品时，把它们的 id 填进 search_galgames 的 ids 一次查完。两边的作品 id 是同一个数。" +
			"没有用这些工具查过，就不要说本站有或没有某部作品的补丁。" +
			"回答里提到鲲 Galgame 论坛数据里查到的人物、会社时，至少写一次结果里的名字原样（例如结果是「花澤香菜」「柚子软件」，就别只写花泽香菜、柚子社，可以在括号里补上用户的叫法），界面按这个名字在回答后附上它们的卡片。",
	})
	mcp.AddTool(srv, searchGalgamesTool(), s.searchGalgames)
	mcp.AddTool(srv, getGalgameTool(), s.getGalgame)
	mcp.AddTool(srv, searchResourcesTool(), s.searchResources)
	mux := http.NewServeMux()
	mux.Handle(Path, mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	))
	return mux
}

var (
	errSignedOut   = errors.New("无法确认提问用户的身份：登录已失效或令牌无效。请提示用户重新登录鲲 Galgame 补丁后再试。")
	errUnavailable = errors.New("鲲 Galgame 补丁暂时无法处理这个请求，请稍后再试。")
)

// The stance is folded the way the web folds a signed-in reader's
// (shared/utils/nsfwStance.ts): anything short of a confirmed adult who chose
// blur or show reads sfw. userinfo also proves the token, which is the only
// check this listener has.
func (s *server) contentLimit(ctx context.Context, req *mcp.CallToolRequest) (string, error) {
	var header string
	if req.Extra != nil {
		header = req.Extra.Header.Get("Authorization")
	}
	scheme, token, _ := strings.Cut(strings.TrimSpace(header), " ")
	token = strings.TrimSpace(token)
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", errSignedOut
	}
	info, err := s.Profiles.GetUserInfo(ctx, token)
	if err != nil {
		slog.Warn("agent MCP: userinfo refused the token", "error", err)
		return "", errSignedOut
	}
	if info.AdultConfirmed && (info.NsfwDisplay == "blur" || info.NsfwDisplay == "show") {
		return filter.All, nil
	}
	return filter.SFW, nil
}

func readOnly() *mcp.ToolAnnotations {
	closed := false
	return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed}
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}
