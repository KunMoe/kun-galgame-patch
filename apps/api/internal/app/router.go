package app

import (
	"time"

	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/pkg/perm"

	"github.com/gofiber/fiber/v3"
)

func (a *App) RegisterRoutes() {
	a.Fiber.Get("/healthz", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	})

	// The public developer-platform face sits outside /api/v1: the gateway
	// forwards the public prefix unrewritten, so it must be mounted verbatim.
	mountFace(a.Fiber, a.FaceHandler)

	api := a.Fiber.Group("/api/v1")

	auth := middleware.Auth(a.RDB, a.Config.OAuth)
	optionalAuth := middleware.OptionalAuth(a.RDB, a.Config.OAuth)

	api.Post("/trust/callback", middleware.BodyLimit(16*1024), a.TrustHandler.Callback)

	reportRoutes := api.Group("/report", auth)
	reportRoutes.Get("/reasons", a.TrustHandler.GetReasons)
	reportRoutes.Post("/submit", a.TrustHandler.SubmitReport)

	authRoutes := api.Group("/auth")
	authRoutes.Post("/oauth/callback", a.AuthHandler.OAuthCallback)
	authRoutes.Get("/oauth/ecosystem", a.AuthHandler.Ecosystem)
	authRoutes.Post("/logout", a.AuthHandler.Logout)
	authRoutes.Get("/me", auth, a.AuthHandler.Me)
	authRoutes.Patch("/me", auth, a.AuthHandler.UpdateMe)
	authRoutes.Post("/me/avatar", auth, a.AuthHandler.UploadAvatar)
	authRoutes.Put("/me/nsfw", auth, a.AuthHandler.UpdateNsfwDisplay)
	authRoutes.Get("/me/preferences", auth, a.AuthHandler.GetPreferences)
	authRoutes.Put("/me/preferences", auth, a.AuthHandler.UpdatePreferences)
	authRoutes.Get("/me/permissions", auth, a.PermHandler.Mine)

	if a.Config.BotSubmit.Configured() {
		botUser := a.Config.BotSubmit.UserID
		bot := api.Group("/bot", middleware.BotKey(a.Config.BotSubmit.Key))
		bot.Get("/patches/:id/coverage", a.PatchHandler.BotCoverage)
		bot.Post("/patches/:id/resources", func(c fiber.Ctx) error {
			return a.PatchHandler.BotCreateResource(c, botUser)
		})
		bot.Post("/upload/init", func(c fiber.Ctx) error {
			return a.UploadHandler.BotInit(c, botUser)
		})
		bot.Post("/upload/complete", func(c fiber.Ctx) error {
			return a.UploadHandler.BotComplete(c, botUser)
		})
		bot.Post("/upload/resume", func(c fiber.Ctx) error {
			return a.UploadHandler.BotResume(c, botUser)
		})
		bot.Put("/resources/:id/repack", func(c fiber.Ctx) error {
			return a.RepackHandler.Attach(c, botUser)
		})
		bot.Delete("/resources/:id/repack", a.RepackHandler.Withdraw)
		bot.Post("/normalize-jobs/claim", a.NormalizeHandler.Claim)
		bot.Post("/normalize-jobs/:id/complete", func(c fiber.Ctx) error {
			return a.NormalizeHandler.Complete(c, botUser)
		})
		bot.Post("/normalize-jobs/:id/fail", a.NormalizeHandler.Fail)
		bot.Get("/normalize-jobs/comments", a.NormalizeHandler.CommentSources)
		bot.Post("/normalize-jobs/:id/comment", a.NormalizeHandler.RecordComment)
	}

	patchRoutes := api.Group("/patch")

	patchRoutes.Post("/", auth, a.PatchHandler.CreatePatch)

	patchRoutes.Get("/legacy/:id", a.PatchHandler.GetLegacyRedirect)
	patchRoutes.Get("/:id", optionalAuth, a.PatchHandler.GetPatch)
	patchRoutes.Get("/:id/detail", optionalAuth, a.PatchHandler.GetPatchDetail)
	patchRoutes.Get("/:id/comment", optionalAuth, a.CommentHandler.GetPatchComments)
	patchRoutes.Get("/:id/resource", optionalAuth, a.PatchHandler.GetResources)
	patchRoutes.Get("/:id/contributor", a.PatchHandler.GetContributors)
	patchRoutes.Put("/:id/view", a.PatchHandler.IncrementView)
	// Registered before /comment/:postId/... so the literal segment is not read
	// as a post id. It takes ?legacy_id= rather than a path id because the two
	// id spaces overlap: an old comment id is also a plausible post id.
	patchRoutes.Get("/comment/locate", optionalAuth, a.CommentHandler.LocateComment)
	patchRoutes.Get("/comment/:postId/markdown", a.CommentHandler.GetCommentMarkdown)
	patchRoutes.Get("/comment/:postId/replies", optionalAuth, a.CommentHandler.GetCommentReplies)
	patchRoutes.Get("/comment/:postId", optionalAuth, a.CommentHandler.GetComment)
	patchRoutes.Get("/resource/:resourceId/comment", optionalAuth, a.CommentHandler.GetResourceComments)

	patchRoutes.Put("/:id", auth, a.PatchHandler.UpdatePatch)
	patchRoutes.Delete("/:id", auth, a.PatchHandler.DeletePatch)
	patchRoutes.Post("/:id/comment", auth, a.CommentHandler.CreatePatchComment)
	patchRoutes.Put("/comment/:postId", auth, a.CommentHandler.UpdateComment)
	patchRoutes.Delete("/comment/:postId", auth, a.CommentHandler.DeleteComment)
	patchRoutes.Put("/comment/:postId/like", auth, a.CommentHandler.LikeComment)
	patchRoutes.Delete("/comment/:postId/like", auth, a.CommentHandler.UnlikeComment)
	patchRoutes.Post("/comment/:postId/flag", auth, a.CommentHandler.FlagComment)
	patchRoutes.Put("/comment/:postId/pin", auth, middleware.RequirePermission(perm.CommentPin), a.CommentHandler.PinComment)
	patchRoutes.Delete("/comment/:postId/pin", auth, middleware.RequirePermission(perm.CommentPin), a.CommentHandler.UnpinComment)
	patchRoutes.Post("/comment/:postId/restore", auth, middleware.RequirePermission(perm.CommentDeleteAny), a.CommentHandler.RestoreComment)
	patchRoutes.Post("/resource/:resourceId/comment", auth, a.CommentHandler.CreateResourceComment)
	patchRoutes.Post("/:id/resource", auth, a.PatchHandler.CreateResource)
	patchRoutes.Put("/resource/:resourceId", auth, a.PatchHandler.UpdateResource)
	patchRoutes.Delete("/resource/:resourceId", auth, a.PatchHandler.DeleteResource)
	patchRoutes.Put("/resource/:resourceId/disable", auth, a.PatchHandler.ToggleResourceDisable)
	patchRoutes.Put("/:id/resource/order", auth, middleware.RequirePermission(perm.ResourceReorder), a.PatchHandler.ReorderResources)
	patchRoutes.Get(
		"/resource/:resourceId/link",
		optionalAuth,
		middleware.RateLimit(a.RDB, "resource-link", 30, time.Minute),
		a.PatchHandler.GetResourceDownloadInfo,
	)
	patchRoutes.Put(
		"/resource/:resourceId/download",
		optionalAuth,
		middleware.RateLimit(a.RDB, "resource-download", 60, time.Minute),
		a.PatchHandler.IncrementResourceDownload,
	)
	patchRoutes.Put("/resource/:resourceId/like", auth, a.PatchHandler.ToggleResourceLike)
	patchRoutes.Put("/resource/:resourceId/favorite", auth, a.PatchHandler.ToggleResourceFavorite)
	patchRoutes.Get(
		"/resource/:resourceId/revisions",
		middleware.RateLimit(a.RDB, "resource-revisions", 60, time.Minute),
		a.PatchHandler.GetResourceRevisions,
	)
	patchRoutes.Get("/:id/favorite", auth, a.PatchHandler.GetFavorite)
	patchRoutes.Put("/:id/favorite", auth, a.PatchHandler.ToggleFavorite)
	patchRoutes.Get("/:id/folder", auth, a.PatchHandler.FoldersForPatch)
	patchRoutes.Put("/:id/folder", auth, a.PatchHandler.SetPatchFolders)

	patchRoutes.Get("/:id/rating", optionalAuth, a.RatingHandler.List)
	patchRoutes.Get("/:id/record", auth, a.RatingHandler.GetRecord)
	patchRoutes.Put("/:id/record", auth, a.RatingHandler.PutRecord)
	patchRoutes.Delete("/rating/:ratingId", auth, a.RatingHandler.Delete)

	api.Get("/galgame/calendar", optionalAuth, a.CommonHandler.GetGalgameCalendar)
	api.Get(
		"/galgame/character/:id",
		middleware.RateLimit(a.RDB, "galgame-entity", 120, time.Minute),
		a.CommonHandler.GetGalgameCharacter,
	)
	api.Get(
		"/galgame/character/:id/works",
		middleware.RateLimit(a.RDB, "galgame-entity", 120, time.Minute),
		a.CommonHandler.GetGalgameCharacterWorks,
	)
	api.Get(
		"/galgame/staff/:id",
		middleware.RateLimit(a.RDB, "galgame-entity", 120, time.Minute),
		a.CommonHandler.GetGalgameStaff,
	)
	api.Get(
		"/galgame/staff/:id/works",
		middleware.RateLimit(a.RDB, "galgame-entity", 120, time.Minute),
		a.CommonHandler.GetGalgameStaffWorks,
	)
	api.Get("/galgame/mine", auth, a.PatchHandler.ListMyGalgames)
	api.Get("/galgame/search/publish", auth, a.PatchHandler.SearchGalgameForPublish)
	api.Post("/galgame/submit", auth, a.PatchHandler.SubmitGalgame)
	api.Post("/galgame/:gid/claim", auth, a.PatchHandler.ClaimGalgame)
	api.Delete("/galgame/:gid", auth, a.PatchHandler.WithdrawGalgameSubmission)

	// Folders are the catalog's, not this site's; these routes are a thin
	// face over /v2/me/folders and /v2/folders carrying the reader's own token.
	folderRoutes := api.Group("/folder")
	folderRoutes.Get("", auth, a.PatchHandler.MyFolders)
	folderRoutes.Post("", auth, a.PatchHandler.CreateFolder)
	folderRoutes.Get("/:folderId", optionalAuth, a.PatchHandler.FolderDetail)
	folderRoutes.Patch("/:folderId", auth, a.PatchHandler.UpdateFolder)
	folderRoutes.Delete("/:folderId", auth, a.PatchHandler.DeleteFolder)

	tagBlockRoutes := api.Group("/tag-block", auth)
	tagBlockRoutes.Get("", a.PatchHandler.MyTagBlocks)
	tagBlockRoutes.Get("/:tagId", a.PatchHandler.MyTagBlock)
	tagBlockRoutes.Put("/:tagId", a.PatchHandler.PutTagBlock)
	tagBlockRoutes.Delete("/:tagId", a.PatchHandler.DeleteTagBlock)

	userRoutes := api.Group("/user")

	userRoutes.Post("/check-in", auth, a.UserHandler.CheckIn)
	userRoutes.Get("/search", auth, a.UserHandler.SearchUsers)
	userRoutes.Get("/moemoepoint/log", auth, a.UserHandler.GetMoemoepointLog)

	userRoutes.Get("/creator/status", auth, a.UserHandler.CreatorStatus)
	userRoutes.Post("/creator/apply", auth, a.UserHandler.CreatorApply)
	userRoutes.Get("/privacy", auth, a.LibraryHandler.GetPrivacy)
	userRoutes.Patch("/privacy", auth, a.LibraryHandler.SetPrivacy)

	historyRoutes := api.Group("/history", auth)
	historyRoutes.Get("/setting", a.HistoryHandler.GetSetting)
	historyRoutes.Put("/setting", a.HistoryHandler.PutSetting)
	historyRoutes.Get("/work", a.HistoryHandler.Works)
	historyRoutes.Get("/resource", a.HistoryHandler.Resources)
	historyRoutes.Put("/work/:id", a.HistoryHandler.RecordWork)
	historyRoutes.Put("/resource/:id", a.HistoryHandler.RecordResource)
	historyRoutes.Delete("", a.HistoryHandler.Clear)

	userRoutes.Get("/:id", optionalAuth, a.UserHandler.GetUserInfo)
	userRoutes.Get("/:id/floating", a.UserHandler.GetUserFloating)
	userRoutes.Get("/:id/patch", a.UserHandler.GetUserPatches)
	userRoutes.Get("/:id/resource", a.UserHandler.GetUserResources)
	// optionalAuth is load-bearing here. Since the folder cutover this handler
	// asks the catalog with the reader's own token, and a private folder
	// answers only to its owner. Registered bare it read every shelf as a
	// stranger, and 3953 people were shown an empty 收藏 tab over their own
	// favourites.
	userRoutes.Get("/:id/favorite", optionalAuth, a.UserHandler.GetUserFavorites)
	userRoutes.Get("/:id/folder", optionalAuth, a.PatchHandler.UserFolders)
	userRoutes.Get("/:id/library", optionalAuth, a.LibraryHandler.Get)
	userRoutes.Get("/:id/comment", a.CommentHandler.GetUserComments)
	userRoutes.Get("/:id/contribute", a.UserHandler.GetUserContributions)
	userRoutes.Get("/:id/follower", optionalAuth, a.UserHandler.GetFollowers)
	userRoutes.Get("/:id/following", optionalAuth, a.UserHandler.GetFollowing)

	userRoutes.Put("/:id/follow", auth, a.UserHandler.Follow)
	userRoutes.Delete("/:id/follow", auth, a.UserHandler.Unfollow)
	userRoutes.Patch("/:id/follow", auth, a.UserHandler.SetFollowNotify)

	// The comment walls a reader follows, addressed by the wall's anchor. A
	// read receipt is a POST the reader makes and is never inferred from the
	// wall's GET: a read face with a write side effect cannot be cached,
	// retried or prefetched safely.
	communityRoutes := api.Group("/community", auth)
	communityRoutes.Get("/unread", a.CommunityHandler.Unread)
	communityRoutes.Post("/wall/read", a.CommunityHandler.ReadWall)
	communityRoutes.Post("/wall/notification", a.CommunityHandler.SetWallNotification)
	communityRoutes.Get("/following", a.FollowingHandler.Groups)
	communityRoutes.Get("/following/unseen", a.FollowingHandler.Unseen)
	communityRoutes.Put("/following/seen", a.FollowingHandler.MarkSeen)
	communityRoutes.Get("/following/group/:id", a.FollowingHandler.GroupItems)
	communityRoutes.Get("/activity-settings", a.FollowingHandler.ActivitySetting)
	communityRoutes.Put("/activity-settings", a.FollowingHandler.SetActivitySetting)

	msgRoutes := api.Group("/message", auth)
	msgRoutes.Get("/", a.MessageHandler.GetMessages)
	msgRoutes.Get("/all", a.MessageHandler.GetAllMessages)
	msgRoutes.Get("/unread", a.MessageHandler.GetUnreadTypes)
	msgRoutes.Put("/read", a.MessageHandler.MarkAsRead)

	need := middleware.RequirePermission
	adminRoutes := api.Group("/admin", auth, middleware.RequireAnyPermission(perm.InGroup(perm.GroupAdmin)...))

	// The admin comment queue reads the community primitive like every other
	// comment surface: a keyword search over the walls, or the newest comments
	// when there is none. There is no approve face — community has no
	// pre-moderation, and site_setting never carried an enabled comment_verify.
	adminRoutes.Get("/comment", need(perm.AdminAccess), a.CommentHandler.SearchComments)
	adminRoutes.Get("/comment/recent", need(perm.AdminAccess), a.CommentHandler.GetGlobalComments)
	adminRoutes.Put("/comment/:postId", need(perm.CommentEditAny), a.CommentHandler.UpdateComment)
	adminRoutes.Delete("/comment/:postId", need(perm.CommentDeleteAny), a.CommentHandler.DeleteComment)

	adminRoutes.Get("/resource", need(perm.AdminAccess), a.AdminHandler.GetResources)
	adminRoutes.Put("/resource/:id", need(perm.ResourceEditAny), a.AdminHandler.UpdateResource)
	adminRoutes.Delete("/resource/:id", need(perm.ResourceDeleteAny), a.AdminHandler.DeleteResource)
	adminRoutes.Get("/resource/:id/history", need(perm.AdminAccess), a.AdminHandler.GetResourceFileHistory)

	adminRoutes.Get("/user/:id/purge-preview", need(perm.UserPurge), a.AdminHandler.GetUserPurgePreview)
	adminRoutes.Post("/user/:id/purge", need(perm.UserPurge), a.AdminHandler.PurgeUser)

	adminRoutes.Get("/setting/creator-only", need(perm.AdminAccess), a.AdminHandler.GetCreatorOnly)
	adminRoutes.Put("/setting/creator-only", need(perm.SettingManage), a.AdminHandler.SetCreatorOnly)
	adminRoutes.Get("/setting/dlsite", need(perm.AdminAccess), a.AdminHandler.GetDlsiteSetting)
	adminRoutes.Put("/setting/dlsite", need(perm.SettingManage), a.AdminHandler.SetDlsiteSetting)
	adminRoutes.Get("/setting/upload", need(perm.AdminAccess), a.UploadHandler.GetTierSetting)
	adminRoutes.Put("/setting/upload", need(perm.SettingManage), a.UploadHandler.SetTierSetting)
	adminRoutes.Get("/setting/env", need(perm.SettingManage), a.EnvHandler.Get)
	adminRoutes.Get("/setting/env/changes", need(perm.SettingManage), a.EnvHandler.Changes)
	adminRoutes.Put("/setting/env/:variable", need(perm.SettingManage), a.EnvHandler.Put)
	adminRoutes.Delete("/setting/env/:variable", need(perm.SettingManage), a.EnvHandler.Delete)

	adminRoutes.Get("/trust/review-items", need(perm.TrustReview), a.TrustHandler.ListReviewItems)
	adminRoutes.Get("/trust/review-items/:id", need(perm.TrustReview), a.TrustHandler.GetReviewItem)
	adminRoutes.Post("/trust/review-items/:id/claim", need(perm.TrustReview), a.TrustHandler.ClaimReviewItem)
	adminRoutes.Post("/trust/review-items/:id/decide", need(perm.TrustReview), a.TrustHandler.DecideReviewItem)

	adminRoutes.Get("/stats", need(perm.AdminAccess), a.AdminHandler.GetStats)
	adminRoutes.Get("/stats/sum", need(perm.AdminAccess), a.AdminHandler.GetStatsSum)
	adminRoutes.Get("/log", need(perm.AdminAccess), a.AdminHandler.GetLogs)

	adminRoutes.Get("/galgame", need(perm.AdminAccess), a.AdminHandler.GetGalgame)

	adminRoutes.Get("/patch/orphans", need(perm.AdminAccess), a.AdminHandler.GetOrphanPatches)
	adminRoutes.Get("/catalog-merges", need(perm.AdminAccess), a.AdminHandler.GetMergeRecords)
	adminRoutes.Post("/catalog-merges/:id/undo", need(perm.CatalogMergeUndo), a.AdminHandler.RetryMergeUndo)

	adminRoutes.Get("/permission", need(perm.PermissionManage), a.PermHandler.GetMatrix)
	adminRoutes.Put("/permission/role", need(perm.PermissionManage), a.PermHandler.UpdateRoles)
	adminRoutes.Get("/permission/users", need(perm.PermissionManage), a.PermHandler.GetOverridden)
	adminRoutes.Get("/permission/user/:id", need(perm.PermissionManage), a.PermHandler.GetUser)
	adminRoutes.Put("/permission/user/:id", need(perm.PermissionManage), a.PermHandler.ReplaceUser)
	adminRoutes.Get("/permission/change", need(perm.PermissionManage), a.PermHandler.GetChanges)

	adminRoutes.Get("/doc", need(perm.DocManage), a.DocHandler.AdminListPosts)
	adminRoutes.Get("/doc/:id", need(perm.DocManage), a.DocHandler.AdminGetPost)
	adminRoutes.Post("/doc", need(perm.DocManage), a.DocHandler.CreatePost)
	adminRoutes.Put("/doc/:id", need(perm.DocManage), a.DocHandler.UpdatePost)
	adminRoutes.Delete("/doc/:id", need(perm.DocManage), a.DocHandler.DeletePost)

	api.Get("/tag/:name", a.PatchHandler.GalgameTaxonomyDetailProxy)
	api.Get("/tag/:tagId/descendants", a.PatchHandler.TagDescendants)
	api.Get("/official/:name", a.PatchHandler.GalgameTaxonomyDetailProxy)
	api.Get("/series/:name", a.PatchHandler.GalgameTaxonomyDetailProxy)

	api.Get("/taxonomy/resolve/:kind/:id", a.PatchHandler.ResolveTaxonomyID)

	api.Get("/home", a.CommonHandler.GetHome)
	api.Get("/home/random", a.PatchHandler.GetRandomPatch)
	api.Get("/galgame", a.CommonHandler.GetGalgameList)
	api.Get("/comment", a.CommentHandler.GetGlobalComments)
	api.Get("/search/comment", a.CommentHandler.SearchComments)
	api.Get("/resource", a.CommonHandler.GetGlobalResources)
	api.Get("/resource/:id",
		optionalAuth,
		middleware.RateLimit(a.RDB, "resource-detail", 60, time.Minute),
		a.CommonHandler.GetResourceDetail,
	)
	api.Get("/resource/:id/files", optionalAuth, a.ArchiveHandler.Files)
	api.Get("/resource/:id/files/content",
		optionalAuth,
		middleware.RateLimit(a.RDB, "archive-file", 120, time.Minute),
		a.ArchiveHandler.FileContent,
	)

	api.Get("/ranking/user", a.CommonHandler.GetUserRanking)
	api.Get("/ranking/patch", a.CommonHandler.GetPatchRanking)

	chatRoutes := api.Group("/chat", auth)
	chatRoutes.Get("/room", a.ChatHandler.ListRooms)
	chatRoutes.Post("/room", a.ChatHandler.CreateRoom)
	chatRoutes.Post("/room/join", a.ChatHandler.JoinRoom)
	chatRoutes.Post("/room/private", a.ChatHandler.StartPrivate)
	chatRoutes.Get("/room/:link", a.ChatHandler.GetRoomDetail)
	chatRoutes.Get("/room/:link/message", a.ChatHandler.ListMessages)
	chatRoutes.Post("/room/:link/message", a.ChatHandler.CreateMessage)
	chatRoutes.Put("/room/:link/seen", a.ChatHandler.MarkSeen)
	chatRoutes.Put("/message/:id", a.ChatHandler.UpdateMessage)
	chatRoutes.Delete("/message/:id", a.ChatHandler.DeleteMessage)
	chatRoutes.Post("/message/:id/reaction", a.ChatHandler.ToggleReaction)

	imRoutes := api.Group("/im", auth)
	for _, method := range []string{fiber.MethodGet, fiber.MethodPost, fiber.MethodPut, fiber.MethodPatch, fiber.MethodDelete} {
		imRoutes.Add([]string{method}, "/*", a.IMRelay.Forward)
	}

	uploadRoutes := api.Group("/upload", auth)
	uploadRoutes.Get("/quota", a.UploadHandler.Quota)
	uploadRoutes.Post("/init", a.UploadHandler.Init)
	uploadRoutes.Post("/complete", a.UploadHandler.Complete)
	uploadRoutes.Post("/resume", a.UploadHandler.Resume)
	uploadRoutes.Post("/abort", a.UploadHandler.Abort)
	uploadRoutes.Post("/image-service", a.UploadHandler.UploadImageService)

	api.Get("/search", a.CommonHandler.SiteSearch)
	api.Get("/search/overview", a.CommonHandler.SiteSearchOverview)
	api.Get("/search/entity", a.CommonHandler.SiteSearchEntity)
	api.Get("/search/entity/resolve", a.CommonHandler.SiteSearchEntityResolve)
	api.Get("/search/quick", a.CommonHandler.SiteSearchQuick)

	api.Use("/hikari", middleware.HikariCORS())
	api.Get("/hikari", a.CommonHandler.HikariRetired)
	api.Get("/moyu/patch/has-patch", a.CommonHandler.GetMoyuHasPatch)

	api.Get("/doc/posts", a.DocHandler.ListPosts)
	api.Get("/doc/pinned", a.DocHandler.ListPinnedPosts)
	api.Get("/doc/post", a.DocHandler.GetPost)
	api.Put("/doc/view", a.DocHandler.IncrementView)
}
