package handler

import (
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *PatchHandler) Register(r httpapi.Router) {
	h.registerWorks(r.Tag("patch"))
	h.registerResources(r.Tag("resource"))
	h.registerSubmissions(r.Tag("submission"))
	h.registerFolders(r.Tag("folder"))
	h.registerTaxonomy(r.Tag("taxonomy"))
}

func (h *PatchHandler) registerWorks(r httpapi.Router) {
	viewer, user := r.Viewer(), r.User()
	httpapi.Post(user, "/patch", "Open the page of a catalog work", h.CreatePatch)
	httpapi.Get(r, "/patch/legacy/{id}", "Find a page by its number from before the renumber", h.GetLegacyRedirect)
	httpapi.Get(viewer, "/patch/{id}", "Read a work page's header", h.GetPatch)
	httpapi.Get(viewer, "/patch/{id}/detail", "Read a work page's details", h.GetPatchDetail)
	httpapi.Put(user, "/patch/{id}", "Edit a page", h.UpdatePatch)
	httpapi.Delete(user, "/patch/{id}", "Delete a page", h.DeletePatch)
	httpapi.Put(r, "/patch/{id}/view", "Count a view of a page", h.IncrementView)
	httpapi.Get(r, "/patch/{id}/contributor", "List a page's contributors", h.GetContributors)
	httpapi.Get(user, "/patch/{id}/favorite", "Whether the reader favourited a work", h.GetFavorite)
	httpapi.Put(user, "/patch/{id}/favorite", "Add or remove a favourite", h.ToggleFavorite)
	httpapi.Get(r, "/home/random", "Pick a random page", h.GetRandomPatch)
}

func (h *PatchHandler) registerResources(r httpapi.Router) {
	viewer, user := r.Viewer(), r.User()
	httpapi.Get(viewer, "/patch/{id}/resource", "List a page's patch resources", h.GetResources)
	httpapi.Post(user, "/patch/{id}/resource", "Publish a patch resource", h.CreateResource)
	httpapi.Put(user.Need(perm.ResourceReorder), "/patch/{id}/resource/order", "Reorder a page's resources", h.ReorderResources)
	httpapi.Put(user, "/patch/resource/{id}", "Edit a resource", h.UpdateResource)
	httpapi.Delete(user, "/patch/resource/{id}", "Delete a resource", h.DeleteResource)
	httpapi.Put(user, "/patch/resource/{id}/disable", "Close or reopen a resource's downloads", h.ToggleResourceDisable)
	httpapi.Get(viewer.Limit("resource-link", 30, time.Minute), "/patch/resource/{id}/link", "Get a resource's download link", h.GetResourceDownloadInfo)
	httpapi.Put(viewer.Limit("resource-download", 60, time.Minute), "/patch/resource/{id}/download", "Count a download", h.IncrementResourceDownload)
	httpapi.Put(user, "/patch/resource/{id}/like", "Like a resource or take it back", h.ToggleResourceLike)
	httpapi.Put(user, "/patch/resource/{id}/favorite", "Favourite a resource or take it back", h.ToggleResourceFavorite)
	httpapi.Get(r.Limit("resource-revisions", 60, time.Minute), "/patch/resource/{id}/revisions", "List a resource's edits", h.GetResourceRevisions)
}

func (h *PatchHandler) registerSubmissions(r httpapi.Router) {
	user := r.User()
	httpapi.Get(user, "/galgame/mine", "List the reader's catalog submissions", h.ListMyGalgames)
	httpapi.Get(user, "/galgame/search/publish", "Search works to publish under", h.SearchGalgameForPublish)
	httpapi.Post(user, "/galgame/submit", "Submit a new work to the catalog", h.SubmitGalgame)
	httpapi.Post(user, "/galgame/{id}/claim", "Put a submitted work live", h.ClaimGalgame)
	httpapi.Delete(user, "/galgame/{id}", "Withdraw a submission", h.WithdrawGalgameSubmission)
}

// Folders and tag blocks are the catalog's, not this site's: these operations
// are a thin face over /v2/me and /v2/folders carrying the reader's own token.
func (h *PatchHandler) registerFolders(r httpapi.Router) {
	viewer, user := r.Viewer(), r.User()
	httpapi.Get(user, "/folder", "List the reader's folders", h.MyFolders)
	httpapi.Post(user, "/folder", "Create a folder", h.CreateFolder)
	httpapi.Get(viewer, "/folder/{id}", "Read a folder and its works", h.FolderDetail)
	httpapi.Patch(user, "/folder/{id}", "Edit a folder", h.UpdateFolder)
	httpapi.Delete(user, "/folder/{id}", "Delete a folder", h.DeleteFolder)
	httpapi.Get(viewer, "/user/{id}/folder", "List a user's folders", h.UserFolders)
	httpapi.Get(user, "/patch/{id}/folder", "Which of the reader's folders hold a work", h.FoldersForPatch)
	httpapi.Put(user, "/patch/{id}/folder", "Choose which folders hold a work", h.SetPatchFolders)

	blocks := user.Tag("tag-block")
	httpapi.Get(blocks, "/tag-block", "List the tags the reader blocks", h.MyTagBlocks)
	httpapi.Get(blocks, "/tag-block/{id}", "Whether the reader blocks a tag", h.MyTagBlock)
	httpapi.Put(blocks, "/tag-block/{id}", "Block a tag", h.PutTagBlock)
	httpapi.Delete(blocks, "/tag-block/{id}", "Unblock a tag", h.DeleteTagBlock)
}

func (h *PatchHandler) registerTaxonomy(r httpapi.Router) {
	httpapi.Get(r, "/tag/{name}", "Read a tag and its works", h.TagPage)
	httpapi.Get(r, "/tag/{id}/descendants", "List the tags below a tag", h.TagDescendants)
	httpapi.Get(r, "/official/{name}", "Read a company and its works", h.CompanyPage)
	httpapi.Get(r, "/series/{name}", "Read a series and its works", h.SeriesPage)
	httpapi.Get(r, "/taxonomy/resolve/{kind}/{id}", "Find an entry by its id from before the catalog cutover", h.ResolveTaxonomyID)
}

func (b *Bot) Register(r httpapi.Router) {
	httpapi.Get(r, "/bot/patches/{id}/coverage", "Which patches a work already has", b.Coverage)
	httpapi.Post(r, "/bot/patches/{id}/resources", "Publish a patch resource as the bot", b.CreateResource)
}
