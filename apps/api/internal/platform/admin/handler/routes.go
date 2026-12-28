package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *AdminHandler) RegisterAdmin(r httpapi.Router) {
	read := r.Need(perm.AdminAccess)

	httpapi.Get(read, "/admin/resource", "List every patch resource", h.GetResources)
	httpapi.Put(r.Need(perm.ResourceEditAny), "/admin/resource/{id}", "Edit any resource's note", h.UpdateResource)
	httpapi.Delete(r.Need(perm.ResourceDeleteAny), "/admin/resource/{id}", "Delete any resource", h.DeleteResource)
	httpapi.Get(read, "/admin/resource/{id}/history", "List the files a resource used to carry", h.GetResourceFileHistory)

	httpapi.Get(r.Need(perm.UserPurge), "/admin/user/{id}/purge-preview", "Count what a purge would remove", h.GetUserPurgePreview)
	httpapi.Post(r.Need(perm.UserPurge), "/admin/user/{id}/purge", "Purge an account's content", h.PurgeUser)

	httpapi.Get(read, "/admin/setting/creator-only", "Read whether publishing is limited to creators", h.GetCreatorOnly)
	httpapi.Put(r.Need(perm.SettingManage), "/admin/setting/creator-only", "Choose whether publishing is limited to creators", h.SetCreatorOnly)
	httpapi.Get(read, "/admin/setting/dlsite", "Read the DLsite purchase entry", h.GetDlsiteSetting)
	httpapi.Put(r.Need(perm.SettingManage), "/admin/setting/dlsite", "Change the DLsite purchase entry", h.SetDlsiteSetting)

	httpapi.Get(read, "/admin/stats", "Count recent activity", h.GetStats)
	httpapi.Get(read, "/admin/stats/sum", "Count everything", h.GetStatsSum)
	httpapi.Get(read, "/admin/log", "List staff actions", h.GetLogs)
	httpapi.Get(read, "/admin/galgame", "List every work page", h.GetGalgame)
	httpapi.Get(read, "/admin/patch/orphans", "List pages catalog cannot name", h.GetOrphanPatches)
	httpapi.Get(read, "/admin/catalog-merges", "List what the catalog merge cron did", h.GetMergeRecords)
	httpapi.Post(r.Need(perm.CatalogMergeUndo), "/admin/catalog-merges/{id}/undo", "Retry a failed undo of a merge", h.RetryMergeUndo)
}
