package browse

import (
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *Handler) Register(r httpapi.Router) {
	works := r.Tag("galgame")
	httpapi.Get(works, "/home", "Read the home page", h.GetHome)
	httpapi.Get(works, "/galgame", "List works with patches, or the whole library", h.GetGalgameList)
	httpapi.Get(works.Viewer(), "/galgame/calendar", "List a month's releases", h.GetGalgameCalendar)
	httpapi.Get(works, "/ranking/patch", "Rank pages", h.GetPatchRanking)
	httpapi.Get(works.Limit("sitemap", 10, time.Minute), "/sitemap", "List every page and resource a search engine may index", h.GetSitemap)
	httpapi.Get(works, "/moyu/patch/has-patch", "List the VNDB ids that have a patch", h.GetMoyuHasPatch)

	entities := works.Limit("galgame-entity", 120, time.Minute)
	httpapi.Get(entities, "/galgame/character/{id}", "Read a character", h.GetGalgameCharacter)
	httpapi.Get(entities, "/galgame/character/{id}/works", "List a character's works", h.GetGalgameCharacterWorks)
	httpapi.Get(entities, "/galgame/staff/{id}", "Read a staff member", h.GetGalgameStaff)
	httpapi.Get(entities, "/galgame/staff/{id}/works", "List a staff member's works", h.GetGalgameStaffWorks)

	resources := r.Tag("resource")
	httpapi.Get(resources, "/resource", "List patch resources", h.GetGlobalResources)
	httpapi.Get(resources.Viewer().Limit("resource-detail", 60, time.Minute), "/resource/{id}", "Read a resource's page", h.GetResourceDetail)

	httpapi.Get(r.Tag("user"), "/ranking/user", "Rank users", h.GetUserRanking)

	search := r.Tag("search")
	httpapi.Get(search, "/search", "Search one category", h.SiteSearch)
	httpapi.Get(search, "/search/overview", "Search every category at once", h.SiteSearchOverview)
	httpapi.Get(search, "/search/quick", "Search for the command palette", h.SiteSearchQuick)
	httpapi.Get(search, "/search/entity", "Search catalog entries", h.SiteSearchEntity)
	httpapi.Get(search, "/search/entity/resolve", "Name the entries of a shared filter link", h.SiteSearchEntityResolve)
}
