package upload

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *Handler) Register(r httpapi.Router) {
	r = r.Tag("upload").User()
	httpapi.Get(r, "/upload/quota", "Read the reader's upload limits", h.Quota)
	httpapi.Post(r, "/upload/init", "Start an upload", h.Init)
	httpapi.Post(r, "/upload/complete", "Finish an upload", h.Complete)
	httpapi.Post(r, "/upload/resume", "Resume an upload", h.Resume)
	httpapi.Post(r, "/upload/abort", "Abandon an upload", h.Abort)
	httpapi.Post(r, "/upload/image-service", "Upload a picture for content", h.UploadImageService)
}

func (h *Handler) RegisterAdmin(r httpapi.Router) {
	httpapi.Get(r.Need(perm.AdminAccess), "/admin/setting/upload", "Read the per-role upload limits", h.GetTierSetting)
	httpapi.Put(r.Need(perm.SettingManage), "/admin/setting/upload", "Change the per-role upload limits", h.SetTierSetting)
}
