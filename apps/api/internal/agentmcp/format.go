package agentmcp

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	galgameKind  = "moyu:galgame"
	resourceKind = "moyu:resource"
	noteRunes    = 160
	maxResources = 20
)

var cst = time.FixedZone("CST", 8*60*60)

type Card struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Title        string `json:"title"`
	Subtitle     string `json:"subtitle,omitempty"`
	Cover        string `json:"cover,omitempty"`
	Summary      string `json:"summary,omitempty"`
	Facts        []Fact `json:"facts"`
	URL          string `json:"url"`
	ContentLimit string `json:"content_limit"`
	SameAs       string `json:"same_as,omitempty"`
}

type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Cards struct {
	Cards []Card `json:"cards"`
}

func galgameURL(id int) string { return "/galgame/" + strconv.Itoa(id) }

func resourceURL(id int) string { return "/resource/" + strconv.Itoa(id) }

func contentLimitOf(v string) string {
	if v == "sfw" {
		return "sfw"
	}
	return "nsfw"
}

func httpsOnly(u string) string {
	if strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}

func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(cst).Format("2006-01-02")
}

func appendFact(facts []Fact, label, value string) []Fact {
	if value == "" {
		return facts
	}
	return append(facts, Fact{Label: label, Value: value})
}

func galgameCard(g Galgame) Card {
	facts := appendFact(nil, "补丁类型", labels(g.Types, typeLabels))
	facts = appendFact(facts, "语言", labels(g.Languages, languageLabels))
	facts = appendFact(facts, "平台", labels(g.Platforms, platformLabels))
	facts = appendFact(facts, "补丁数", strconv.Itoa(g.Resources))
	facts = appendFact(facts, "下载", strconv.Itoa(g.Downloads))
	facts = appendFact(facts, "补丁更新", day(g.ResourceUpdated))
	facts = appendFact(facts, "发售", g.ReleaseDate)
	return Card{
		Kind: galgameKind, ID: strconv.Itoa(g.ID), Title: g.Title,
		Subtitle: strings.Join(g.Aliases, " / "), Cover: httpsOnly(g.Cover), Facts: facts,
		URL: galgameURL(g.ID), ContentLimit: contentLimitOf(g.ContentLimit), SameAs: "work:" + strconv.Itoa(g.ID),
	}
}

// The agent attaches a card only when the answer names its title. Answers name
// the work (《温柔魔法的咏唱方法》（资源 #10918）), not the uploader's file name,
// so while the title was that name no resource card ever showed. One work's
// resources then share a title and the agent folds them into one card, which is
// why get_galgame sends only the work's.
func resourceCard(r Resource) Card {
	facts := appendFact(nil, "类型", labels(r.Types, typeLabels))
	facts = appendFact(facts, "语言", labels(r.Languages, languageLabels))
	facts = appendFact(facts, "平台", labels(r.Platforms, platformLabels))
	facts = appendFact(facts, "AI 模型", r.ModelName)
	facts = appendFact(facts, "汉化组", r.Group)
	facts = appendFact(facts, "大小", r.Size)
	facts = appendFact(facts, "下载", strconv.Itoa(r.Downloads))
	facts = appendFact(facts, "更新", day(r.Updated))
	title := r.Galgame
	if title == "" {
		title = resourceName(r)
	}
	return Card{
		Kind: resourceKind, ID: strconv.Itoa(r.ID), Title: title,
		Subtitle: resourceName(r), Cover: httpsOnly(r.Cover), Summary: excerpt(r.Note, noteRunes), Facts: facts,
		URL: resourceURL(r.ID), ContentLimit: contentLimitOf(r.ContentLimit),
	}
}

func resourceName(r Resource) string {
	if name := strings.TrimSpace(r.Name); name != "" {
		return name
	}
	return labels(r.Types, typeLabels)
}

func galgameLine(g Galgame) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s（#%d）", g.Title, g.ID)
	if len(g.Aliases) > 0 {
		b.WriteString("，又名 " + strings.Join(g.Aliases, " / "))
	}
	if g.ReleaseDate != "" {
		b.WriteString("，" + g.ReleaseDate + " 发售")
	}
	fmt.Fprintf(&b, "。本站 %d 个补丁", g.Resources)
	if t := labels(g.Types, typeLabels); t != "" {
		b.WriteString("：" + t)
	}
	if l := labels(g.Languages, languageLabels); l != "" {
		b.WriteString("；语言 " + l)
	}
	if p := labels(g.Platforms, platformLabels); p != "" {
		b.WriteString("；平台 " + p)
	}
	fmt.Fprintf(&b, "；下载 %d 次", g.Downloads)
	if d := day(g.ResourceUpdated); d != "" {
		b.WriteString("；补丁更新于 " + d)
	}
	b.WriteString("。页面 " + galgameURL(g.ID))
	return b.String()
}

func resourceLine(r Resource, withWork bool) string {
	var b strings.Builder
	if withWork && r.Galgame != "" {
		fmt.Fprintf(&b, "《%s》（#%d）的补丁 ", r.Galgame, r.GalgameID)
	}
	fmt.Fprintf(&b, "%s（资源 #%d）", resourceName(r), r.ID)
	if t := labels(r.Types, typeLabels); t != "" {
		b.WriteString("；" + t)
	}
	if l := labels(r.Languages, languageLabels); l != "" {
		b.WriteString("；语言 " + l)
	}
	if p := labels(r.Platforms, platformLabels); p != "" {
		b.WriteString("；平台 " + p)
	}
	if r.ModelName != "" {
		b.WriteString("；AI 模型 " + r.ModelName)
	}
	if r.Group != "" {
		b.WriteString("；汉化组 " + r.Group)
	}
	if r.Size != "" {
		b.WriteString("；大小 " + r.Size)
	}
	if r.Hosted {
		b.WriteString("；本站托管下载")
	} else {
		b.WriteString("；外部链接下载")
	}
	fmt.Fprintf(&b, "；下载 %d 次", r.Downloads)
	if d := day(r.Updated); d != "" {
		b.WriteString("；更新于 " + d)
	}
	b.WriteString("。页面 " + resourceURL(r.ID))
	if n := excerpt(r.Note, noteRunes); n != "" {
		b.WriteString("\n   说明：" + n)
	}
	return b.String()
}

func galgameDetail(g Galgame, resources []Resource) string {
	var b strings.Builder
	b.WriteString(galgameLine(g))
	if g.Resources == 0 || len(resources) == 0 {
		b.WriteString("\n本站暂时没有这部作品的补丁资源。")
		return b.String()
	}
	shown := resources[:min(len(resources), maxResources)]
	fmt.Fprintf(&b, "\n本站的补丁资源（共 %d 个，列出 %d 个）：\n", len(resources), len(shown))
	for i, r := range shown {
		fmt.Fprintf(&b, "%d. %s\n", i+1, resourceLine(r, false))
	}
	b.WriteString("下载链接、提取码和解压密码不在这里，请让用户打开资源页面下载。")
	return b.String()
}

func excerpt(s string, n int) string {
	s = strings.ReplaceAll(s, "\\\n", "\n")
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}
