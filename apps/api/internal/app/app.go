package app

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/cache"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/account"
	adminHandler "kun-galgame-patch-api/internal/platform/admin/handler"
	adminRepo "kun-galgame-patch-api/internal/platform/admin/repository"
	adminService "kun-galgame-patch-api/internal/platform/admin/service"
	"kun-galgame-patch-api/internal/platform/agent"
	"kun-galgame-patch-api/internal/platform/agent/tools"
	"kun-galgame-patch-api/internal/platform/archive"
	authHandler "kun-galgame-patch-api/internal/platform/auth/handler"
	authRepo "kun-galgame-patch-api/internal/platform/auth/repository"
	authService "kun-galgame-patch-api/internal/platform/auth/service"
	"kun-galgame-patch-api/internal/platform/browse"
	chatHandler "kun-galgame-patch-api/internal/platform/chat/handler"
	chatRepo "kun-galgame-patch-api/internal/platform/chat/repository"
	chatService "kun-galgame-patch-api/internal/platform/chat/service"
	commentHandler "kun-galgame-patch-api/internal/platform/comment/handler"
	commentRepo "kun-galgame-patch-api/internal/platform/comment/repository"
	commentService "kun-galgame-patch-api/internal/platform/comment/service"
	"kun-galgame-patch-api/internal/platform/community/activitypush"
	communityAnchor "kun-galgame-patch-api/internal/platform/community/anchor"
	communityEngagement "kun-galgame-patch-api/internal/platform/community/engagement"
	communityFollowing "kun-galgame-patch-api/internal/platform/community/following"
	communityHandler "kun-galgame-patch-api/internal/platform/community/handler"
	communityInbox "kun-galgame-patch-api/internal/platform/community/inbox"
	docHandler "kun-galgame-patch-api/internal/platform/doc/handler"
	docRepository "kun-galgame-patch-api/internal/platform/doc/repository"
	docService "kun-galgame-patch-api/internal/platform/doc/service"
	"kun-galgame-patch-api/internal/platform/envconfig"
	faceHandler "kun-galgame-patch-api/internal/platform/face/handler"
	faceRepo "kun-galgame-patch-api/internal/platform/face/repository"
	faceService "kun-galgame-patch-api/internal/platform/face/service"
	"kun-galgame-patch-api/internal/platform/favorite"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/history"
	"kun-galgame-patch-api/internal/platform/im"
	messageHandler "kun-galgame-patch-api/internal/platform/message/handler"
	messageRepo "kun-galgame-patch-api/internal/platform/message/repository"
	messageService "kun-galgame-patch-api/internal/platform/message/service"
	"kun-galgame-patch-api/internal/platform/normalize"
	patchHandler "kun-galgame-patch-api/internal/platform/patch/handler"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	patchService "kun-galgame-patch-api/internal/platform/patch/service"
	"kun-galgame-patch-api/internal/platform/permission"
	"kun-galgame-patch-api/internal/platform/rating"
	"kun-galgame-patch-api/internal/platform/repack"
	settingService "kun-galgame-patch-api/internal/platform/setting/service"
	"kun-galgame-patch-api/internal/platform/storelink"
	"kun-galgame-patch-api/internal/platform/trust/enforce"
	"kun-galgame-patch-api/internal/platform/trust/gate"
	trustHandler "kun-galgame-patch-api/internal/platform/trust/handler"
	trustService "kun-galgame-patch-api/internal/platform/trust/service"
	uploadPkg "kun-galgame-patch-api/internal/platform/upload"
	userHandler "kun-galgame-patch-api/internal/platform/user/handler"
	userRepo "kun-galgame-patch-api/internal/platform/user/repository"
	userService "kun-galgame-patch-api/internal/platform/user/service"
	"kun-galgame-patch-api/internal/platform/usercache"
	"kun-galgame-patch-api/pkg/artifactclient"
	"kun-galgame-patch-api/pkg/communityclient"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/imageclient"
	"kun-galgame-patch-api/pkg/moemoepoint"
	"kun-galgame-patch-api/pkg/platformsettings"
	"kun-galgame-patch-api/pkg/storeclient"
	"kun-galgame-patch-api/pkg/trustclient"
	"kun-galgame-patch-api/pkg/userclient"

	"github.com/jackc/pgx/v5/pgxpool"
)

type App struct {
	Handler http.Handler
	// AgentTools serves the MCP tools moyu lends the assistant, on its own
	// internal-only listener.
	AgentTools http.Handler
	assistant  *agent.Relay
	stop       func()
}

// Close stops the background jobs.
func (a *App) Close() { a.stop() }

// CloseStreams ends the streams a shutdown would otherwise wait for.
func (a *App) CloseStreams() { a.assistant.CloseStreams() }

func validateConfig(cfg *config.Config) {
	if cfg.NextMoeAPI.BaseURL != "" && cfg.NextMoeAPI.APIKey == "" {
		panic("KUN_NEXTMOE_API_BASE is set but KUN_NEXTMOE_API_KEY is empty: " +
			"the galgame read face requires an internal-tier API key " +
			"(the legacy /api rollback valve was retired in open-API phase 2 wave 05)")
	}
}

func New(cfg *config.Config) *App {
	validateConfig(cfg)

	db := openDatabase(cfg.Database)
	rdb := cache.NewRedis(cfg.Redis)
	galgame := galgameClient.NewWithKey(cfg.NextMoeAPI.BaseURL, cfg.NextMoeAPI.APIKey).WithRedis(rdb)
	mine := usercache.New(rdb)
	favorites := favorite.New(galgame, mine)

	usrCli := userclient.New(userclient.Config{
		BaseURL:      cfg.OAuth.ServerURL,
		ClientID:     cfg.OAuth.ClientID,
		ClientSecret: cfg.OAuth.ClientSecret,
	})

	authRepository := authRepo.New(db)
	patchRepository := patchRepo.New(db)
	messageRepository := messageRepo.New(db)
	mpClient := moemoepoint.New(moemoepoint.Config{
		BaseURL:      cfg.OAuth.ServerURL,
		ClientID:     cfg.OAuth.ClientID,
		ClientSecret: cfg.OAuth.ClientSecret,
	})
	mpAwarder := moemoepoint.NewAwarder(mpClient, authRepository)

	authSvc := authService.New(authRepository, rdb, cfg.OAuth)
	authHdl := authHandler.New(authSvc, rdb, usrCli, mpAwarder)

	settingSvc := settingService.New(db)

	adminRepository := adminRepo.New(db, patchRepository)

	artCli := artifactclient.New(artifactclient.Config{
		BaseURL:      cfg.Artifact.BaseURL,
		ClientID:     cfg.Artifact.ClientID,
		ClientSecret: cfg.Artifact.ClientSecret,
	})
	if artCli.Configured() {
		slog.Info("artifact client configured", "base_url", cfg.Artifact.BaseURL)
	} else {
		slog.Warn("artifact client NOT configured; resource uploads and download links fail — set KUN_ARTIFACT_SERVICE_BASE_URL + OAuth creds")
	}

	if galgame.V2().Configured() {
		slog.Info("catalog v2 client configured", "base_url", cfg.NextMoeAPI.BaseURL)
	} else {
		slog.Warn("catalog v2 client NOT configured; the claim lifecycle and its cron will not run — set KUN_NEXTMOE_API_BASE + KUN_NEXTMOE_API_KEY")
	}

	var storeCli *storeclient.Client
	if cfg.Dlsite.StoreConfigured() {
		storeCli = storeclient.New(storeclient.Config{
			BaseURL: cfg.Dlsite.StoreAPIBase,
			APIKey:  cfg.Dlsite.StoreAPIKey,
		})
	}
	storeLinks := storelink.New(storelink.Options{
		DB:     db,
		Client: storeCli,
		LinkTemplate: func() string {
			return settingSvc.GetString(context.Background(), settingService.KeyDlsiteLinkTemplate)
		},
		StaticCoupon: func() string {
			return settingSvc.GetString(context.Background(), settingService.KeyDlsiteCouponURL)
		},
	})
	slog.Info("dlsite short links", "enabled", storeLinks.Configured())
	storeStop := storeLinks.Start()

	patchSvc := patchService.New(patchRepository, settingSvc, messageRepository, artCli, galgame, favorites, usrCli, mpAwarder, adminRepository)
	patchHdl := patchHandler.New(patchSvc, galgame, mine, usrCli, storeLinks)

	// Every comment wall on this site lives in the community primitive. An
	// unconfigured client degrades comments (reads answer an empty wall, writes
	// 503) rather than panicking, which is what keeps a prod deploy that has not
	// been given KUN_COMMUNITY_API_BASE from taking the whole site down.
	communityCli := communityclient.New(communityclient.Config{
		BaseURL:      cfg.Community.BaseURL,
		ClientID:     cfg.Community.ClientID,
		ClientSecret: cfg.Community.ClientSecret,
	})
	if communityCli.Configured() {
		slog.Info("community comment backend configured", "base_url", cfg.Community.BaseURL)
	} else {
		slog.Warn("community comment backend NOT configured; comments degrade (reads empty / writes 503) — set KUN_COMMUNITY_API_BASE + OAuth creds")
	}
	commentRepository := commentRepo.New(db, patchRepository)
	commentAnchors := communityAnchor.New(galgame, commentRepository)
	communityInboxSvc := communityInbox.New(communityCli, commentAnchors, db)
	commentSvc := commentService.New(communityCli, commentRepository, commentAnchors, usrCli, galgame, db, mpAwarder, adminRepository, communityInboxSvc)
	commentHdl := commentHandler.New(commentSvc, galgame, patchRepository)
	communityHdl := communityHandler.NewEngagementHandler(communityEngagement.New(communityCli, commentAnchors, communityInboxSvc))
	followingHdl := communityHandler.NewFollowingHandler(communityFollowing.New(communityCli, usrCli))

	userRepository := userRepo.New(db, patchRepository)
	userSvc := userService.New(userRepository, usrCli, galgame, favorites, patchRepository, mpAwarder, commentSvc, communityCli)
	userHdl := userHandler.New(userSvc, galgame, usrCli)

	messageSvc := messageService.New(messageRepository, communityInboxSvc)
	messageHdl := messageHandler.New(messageSvc, usrCli, galgame)

	adminSvc := adminService.New(adminRepository, rdb, settingSvc, patchSvc, galgame, commentSvc, communityCli)
	adminHdl := adminHandler.New(adminSvc, galgame, usrCli)

	trustCli := trustclient.New(trustclient.Config{
		BaseURL:      cfg.Trust.BaseURL,
		ClientID:     cfg.OAuth.ClientID,
		ClientSecret: cfg.OAuth.ClientSecret,
	})
	if trustCli.Configured() {
		slog.Info("trust service client configured", "base_url", cfg.Trust.BaseURL)
	} else {
		slog.Warn("trust service client NOT configured; reporting returns 未启用 — set KUN_TRUST_BASE_URL + OAuth creds")
	}
	if cfg.Trust.BaseURL != "" && cfg.Trust.CallbackSecret == "" {
		slog.Warn("KUN_TRUST_CALLBACK_SECRET is empty: reports and decisions work, but every enforcement callback is refused with 401 and infra dead-letters it")
	}
	// No patch_comment subject: a comment is a community post now, and the
	// primitive runs its own reporting — weighted by the reporter's trust level
	// and past accuracy — with its own review queue. A moyu-side subject would
	// enforce against patch_comment rows nothing writes any more.
	trustRegistry := enforce.Registry{
		"patch_resource": {
			Hide: func(ctx context.Context, id int) error {
				return patchRepository.SetResourceStatus(ctx, id, 2)
			},
			Remove: func(ctx context.Context, id int) error {
				err := patchSvc.DeleteResource(ctx, id, 0, true, "内容违规（审核处置）")
				if stderrors.Is(err, patchService.ErrResourceNotFound) {
					return nil
				}
				return err
			},
			Restore: patchRepository.RestoreResourceFromModHide,
			AuthorID: func(ctx context.Context, id int) (int, error) {
				res, err := patchRepository.GetResource(ctx, id)
				if err != nil {
					return 0, nil
				}
				return res.UserID, nil
			},
		},
	}
	trustEnforce := enforce.NewService(db, trustRegistry, nil)
	trustSvc := trustService.NewTrustService(trustCli, cfg.Trust.Site)
	if trustCli.Configured() {
		callbackURL := cfg.Trust.CallbackURL
		if callbackURL == "" {
			callbackURL = cfg.Site.BaseURL + "/api/v1/trust/callback"
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			trustSvc.RegisterSubjectKinds(ctx, callbackURL, cfg.Trust.CallbackSecret)
		}()
	}
	trustHdl := trustHandler.NewTrustHandler(trustSvc, trustEnforce, cfg.Trust.CallbackSecret)

	ratingStore := rating.NewStore(db)
	ratingSvc := rating.NewService(ratingStore, galgame.V2(), usrCli, gate.New(trustCli))
	ratingHdl := rating.NewHandler(ratingSvc, galgame)
	libraryHdl := rating.NewLibraryHandler(rating.NewLibrary(galgame.V2(), galgame, patchRepository))
	ratingMirror := rating.NewMirror(db, galgame.V2(), ratingStore)

	uploadSvc := uploadPkg.New(artCli, db, rdb)
	imgCli := imageclient.New(imageclient.Config{
		BaseURL:      cfg.ImageService.BaseURL,
		CDNBase:      cfg.ImageService.CDNBase,
		ClientID:     cfg.ImageService.ClientID,
		ClientSecret: cfg.ImageService.ClientSecret,
	})
	if imgCli.Configured() {
		slog.Info("image service client configured", "base_url", cfg.ImageService.BaseURL, "cdn_base", cfg.ImageService.CDNBase)
	} else {
		slog.Warn("image service client NOT configured; image uploads fail and content images lose their dimensions — set KUN_IMAGE_SERVICE_BASE_URL + OAuth creds")
	}

	browseHdl := browse.NewHandler(db, patchRepository, galgame, favorites, usrCli, artCli, commentSvc)
	historyStore := history.NewStore(db)
	historyHdl := history.NewHandler(history.NewService(historyStore, galgame.V2(), galgame, patchRepository, browseHdl))
	faceHdl := faceHandler.New(faceService.New(faceRepo.New(db, patchRepository), usrCli, imgCli, artCli, cfg.Site.BaseURL))
	uploadHdl := uploadPkg.NewHandler(uploadSvc, imgCli, uploadPkg.NewTierStore(settingSvc))
	repackSvc := repack.New(db, artCli, uploadSvc)

	markdown.SetContentImageResolver(imgCli.VariantURL)
	markdown.RegisterContentImageHost(cfg.ImageService.CDNBase)

	contentImageMeta := imgCli.NewMetaResolver(1500 * time.Millisecond)
	markdown.SetContentImageMetaResolver(func(hashes []string) map[string]markdown.ImageMeta {
		got := contentImageMeta.Resolve(hashes)
		out := make(map[string]markdown.ImageMeta, len(got))
		for h, m := range got {
			out[h] = markdown.ImageMeta{Width: m.Width, Height: m.Height, Thumbhash: m.Thumbhash}
		}
		return out
	})

	chatRepository := chatRepo.New(db)
	chatSvc := chatService.New(chatRepository, cfg.Chat.Enabled)
	chatHdl := chatHandler.New(chatSvc, usrCli)

	docRepo := docRepository.New(db)
	docSvc := docService.New(docRepo, imgCli, usrCli)
	docHdl := docHandler.New(docSvc)

	middleware.SecureCookies = cfg.Server.Mode == "prod"

	provisionBotUser(cfg.BotSubmit, patchSvc)

	permissionSvc := permission.New(db, usrCli)
	if err := permissionSvc.Load(context.Background()); err != nil {
		slog.Error("权限覆盖加载失败，所有角色暂按代码基线授权", "error", err)
	}
	permissionStop := permissionSvc.StartRefresher(time.Minute)

	cronStop := jobs{
		pool: db, accounts: authRepository, galgame: galgame, images: imgCli, comments: commentSvc,
		notifications: communityInboxSvc, ratings: ratingMirror, repacks: repackSvc,
		listings: archive.NewSweeper(db, artCli), history: history.NewSync(historyStore, galgame.V2()),
		deletions: account.NewDeletionSync(db, usrCli, adminSvc),
	}.start()
	pushStop := startActivityPush(cfg, db, communityCli, galgame)
	platform := platformsettings.New(cfg.OAuth.ServerURL, cfg.OAuth.ClientID, cfg.OAuth.ClientSecret)
	platformStop := platform.Start()
	assistant := agent.NewRelay(cfg.Agent.BaseURL)
	traffic := &middleware.Traffic{}
	trafficStop := traffic.Start()
	stopBackground := func() {
		platformStop()
		trafficStop()
		permissionStop()
		pushStop()
		cronStop()
		storeStop()
	}

	slog.Info("Application initialized")

	api := domains{
		auth: authHdl, patches: patchHdl, comments: commentHdl, walls: communityHdl, following: followingHdl,
		users: userHdl, messages: messageHdl, admin: adminHdl, browse: browseHdl, uploads: uploadHdl,
		archives: archive.NewHandler(db, patchRepository, artCli), chat: chatHdl, docs: docHdl, trust: trustHdl,
		ratings: ratingHdl, libraries: libraryHdl, history: historyHdl,
		permissions: permission.NewHandler(permissionSvc),
		variables:   envconfig.NewHandler(envconfig.New(db, config.StoreKey()), usrCli),
		features:    agent.NewFeatures(platform, assistant),
	}
	if cfg.BotSubmit.Configured() {
		userID := cfg.BotSubmit.UserID
		api.bot = &botLane{
			key:       cfg.BotSubmit.Key,
			patches:   patchHandler.NewBot(patchSvc, userID),
			uploads:   uploadPkg.NewBot(uploadSvc, userID),
			repacks:   repack.NewHandler(repackSvc, userID),
			normalize: normalize.NewHandler(normalize.New(db, artCli, uploadSvc), userID),
		}
	}
	return &App{
		Handler: newHandler(cfg.CORS, middleware.NewGuard(rdb, cfg.OAuth), api, faceHdl, im.NewRelay(cfg.Chat.BaseURL), assistant, traffic),
		AgentTools: tools.Handler(tools.Deps{
			Profiles: authSvc,
			Store:    &tools.DBStore{Patches: patchRepository, Catalog: galgame},
		}),
		assistant: assistant,
		stop:      stopBackground,
	}
}

func openDatabase(cfg config.DatabaseConfig) *pgxpool.Pool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, cfg)
	if err != nil {
		panic(err.Error())
	}
	slog.Info("PostgreSQL connected")
	return pool
}

func startActivityPush(cfg *config.Config, db *pgxpool.Pool, community *communityclient.Client, galgame *galgameClient.Client) func() {
	if !cfg.ActivityPush.Enabled {
		slog.Info("activity push off (KUN_ACTIVITY_PUSH_ENABLED unset); nothing reaches the following feed")
		return func() {}
	}
	origin := activitypush.Origin(cfg.OAuth.RedirectURI)
	if origin == "" || !community.Configured() {
		slog.Error("activity push NOT started: it needs an https OAUTH_REDIRECT_URI and a configured community client",
			"redirect_uri", cfg.OAuth.RedirectURI, "community", community.Configured())
		return func() {}
	}
	return activitypush.New(db, community, galgame, origin).Start()
}

// provisionBotUser writes the bot's local user row once at boot. The bot lane
// is gated on both variables being set, so a key with no user id (or a
// mistyped one -- config falls back to 0) silently unregisters the routes and
// answers 404; say so rather than leaving the forge to guess.
func provisionBotUser(cfg config.BotSubmit, svc *patchService.PatchService) {
	if !cfg.Configured() {
		if cfg.Key != "" || cfg.UserID != 0 {
			slog.Warn("bot submit lane disabled: KUN_BOT_SUBMIT_KEY and KUN_BOT_SUBMIT_USER_ID must both be set",
				"has_key", cfg.Key != "", "user_id", cfg.UserID)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := svc.EnsureLocalUser(ctx, cfg.UserID); err != nil {
		slog.Error("bot submit lane: provisioning the local user row failed; every submission will fail on the user_id foreign key",
			"user_id", cfg.UserID, "error", err)
		return
	}
	slog.Info("bot submit lane enabled", "user_id", cfg.UserID)
}
