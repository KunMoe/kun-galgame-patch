package handler

import (
	"net/http"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *AuthHandler) Register(r httpapi.Router) {
	r = r.Tag("auth")
	user := r.User()
	httpapi.Handle(r, http.MethodPost, "/auth/oauth/callback", "Exchange an OAuth code for a session", h.OAuthCallback)
	httpapi.Handle(r, http.MethodPost, "/auth/logout", "End the session", h.Logout)
	httpapi.Get(r, "/auth/oauth/ecosystem", "List the sites that share this account", h.Ecosystem)

	httpapi.Get(user, "/auth/me", "Read the signed-in reader", h.Me)
	httpapi.Handle(user, http.MethodPatch, "/auth/me", "Edit the reader's profile", h.UpdateMe)
	httpapi.Handle(user, http.MethodPost, "/auth/me/avatar", "Upload an avatar", h.UploadAvatar)
	httpapi.Handle(user, http.MethodPut, "/auth/me/nsfw", "Choose how adult works are shown", h.UpdateNsfwDisplay)
	httpapi.Handle(user, http.MethodGet, "/auth/me/preferences", "Read the reader's synced preferences", h.GetPreferences)
	httpapi.Handle(user, http.MethodPut, "/auth/me/preferences", "Write the reader's synced preferences", h.UpdatePreferences)
}
