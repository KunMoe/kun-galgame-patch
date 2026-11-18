package app

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"time"

	adminHandler "kun-galgame-patch-api/internal/admin/handler"
	adminRepo "kun-galgame-patch-api/internal/admin/repository"
	adminService "kun-galgame-patch-api/internal/admin/service"
	"kun-galgame-patch-api/internal/agent"
	"kun-galgame-patch-api/internal/agentmcp"
	"kun-galgame-patch-api/internal/archive"
	authHandler "kun-galgame-patch-api/internal/auth/handler"
	authRepo "kun-galgame-patch-api/internal/auth/repository"
	authService "kun-galgame-patch-api/internal/auth/service"
	chatHandler "kun-galgame-patch-api/internal/chat/handler"
	chatRepo "kun-galgame-patch-api/internal/chat/repository"
	chatService "kun-galgame-patch-api/internal/chat/service"
	commentHandler "kun-galgame-patch-api/internal/comment/handler"
	commentRepo "kun-galgame-patch-api/internal/comment/repository"
	commentService "kun-galgame-patch-api/internal/comment/service"
	"kun-galgame-patch-api/internal/common"
	uploadPkg "kun-galgame-patch-api/internal/common/upload"
	"kun-galgame-patch-api/internal/community/activitypush"
	communityAnchor "kun-galgame-patch-api/internal/community/anchor"
	communityEngagement "kun-galgame-patch-api/internal/community/engagement"
	communityFollowing "kun-galgame-patch-api/internal/community/following"
	communityHandler "kun-galgame-patch-api/internal/community/handler"
	communityInbox "kun-galgame-patch-api/internal/community/inbox"
	docHandler "kun-galgame-patch-api/internal/doc/handler"
	docRepository "kun-galgame-patch-api/internal/doc/repository"
	docService "kun-galgame-patch-api/internal/doc/service"
	"kun-galgame-patch-api/internal/face"
	faceHandler "kun-galgame-patch-api/internal/face/handler"
	faceRepo "kun-galgame-patch-api/internal/face/repository"
	faceService "kun-galgame-patch-api/internal/face/service"
	"kun-galgame-patch-api/internal/favorite"
	galgameClient "kun-galgame-patch-api/internal/galgame/client"
	"kun-galgame-patch-api/internal/im"
	"kun-galgame-patch-api/internal/infrastructure/cache"
	cronJobs "kun-galgame-patch-api/internal/infrastructure/cron"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/internal/infrastructure/storelink"
	messageHandler "kun-galgame-patch-api/internal/message/handler"
	messageRepo "kun-galgame-patch-api/internal/message/repository"
	messageService "kun-galgame-patch-api/internal/message/service"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/normalize"
	patchHandler "kun-galgame-patch-api/internal/patch/handler"
	patchRepo "kun-galgame-patch-api/internal/patch/repository"
	patchService "kun-galgame-patch-api/internal/patch/service"
	"kun-galgame-patch-api/internal/permission"
	"kun-galgame-patch-api/internal/rating"
	"kun-galgame-patch-api/internal/repack"
	settingService "kun-galgame-patch-api/internal/setting/service"
	"kun-galgame-patch-api/internal/trust/enforce"
	"kun-galgame-patch-api/internal/trust/gate"
	trustHandler "kun-galgame-patch-api/internal/trust/handler"
	trustService "kun-galgame-patch-api/internal/trust/service"
	userHandler "kun-galgame-patch-api/internal/user/handler"
	userRepo "kun-galgame-patch-api/internal/user/repository"
	userService "kun-galgame-patch-api/internal/user/service"
	"kun-galgame-patch-api/internal/usercache"
	"kun-galgame-patch-api/pkg/artifactclient"
	"kun-galgame-patch-api/pkg/communityclient"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/imageclient"
	"kun-galgame-patch-api/pkg/moemoepoint"
	"kun-galgame-patch-api/pkg/platformsettings"
	"kun-galgame-patch-api/pkg/problem"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/storeclient"
	"kun-galgame-patch-api/pkg/trustclient"
	"kun-galgame-patch-api/pkg/userclient"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type App struct {
	Fiber      *fiber.App
	DB         *gorm.DB
	RDB        *redis.Client
	UserClient *userclient.Client
	Config     *config.Config

	AuthHandler    *authHandler.AuthHandler
	PatchHandler   *patchHandler.PatchHandler
	CommentHandler *commentHandler.Handler
	// CommunityHandler is the read-receipt / subscription face. It is separate
	// from CommentHandler because it is addressed by the wall's anchor, not by
	// a comment the reader wrote.
	CommunityHandler *communityHandler.EngagementHandler
	FollowingHandler *communityHandler.FollowingHandler
	UserHandler      *userHandler.UserHandler
	MessageHandler   *messageHandler.MessageHandler
	AdminHandler     *adminHandler.AdminHandler
	CommonHandler    *common.CommonHandler
	FaceHandler      *faceHandler.Handler
	UploadHandler    *uploadPkg.Handler
	RepackHandler    *repack.Handler
	ArchiveHandler   *archive.Handler
	NormalizeHandler *normalize.Handler
	ChatHandler      *chatHandler.ChatHandler
	IMRelay          *im.Relay
	AgentRelay       *agent.Relay
	Platform         *platformsettings.Client
	AgentMCP         http.Handler
	DocHandler       *docHandler.DocHandler
	TrustHandler     *trustHandler.TrustHandler
	RatingHandler    *rating.Handler
	LibraryHandler   *rating.LibraryHandler
	PermHandler      *permission.Handler

	CronStop func()
}

func validateConfig(cfg *config.Config) {
	if cfg.NextMoeAPI.BaseURL != "" && cfg.NextMoeAPI.APIKey == "" {
		panic("KUN_NEXTMOE_API_BASE is set but KUN_NEXTMOE_API_KEY is empty: " +
			"the galgame read face requires an internal-tier API key " +
			"(the legacy /api rollback valve was retired in open-API phase 2 wave 05)")
	}
}

// credentialSource names where an integration's client credentials came from:
// an empty dedicated id or secret falls back to moyu's OAuth client silently,
// and a half-dedicated pair authenticates as neither.
func credentialSource(id, secret string) string {
	switch {
	case id != "" && secret != "":
		return "dedicated"
	case id == "" && secret == "":
		return "oauth client"
	default:
		return "mixed: one dedicated, one from the oauth client"
	}
}

func New(cfg *config.Config) *App {
	validateConfig(cfg)

	db := database.NewPostgres(cfg.Database, cfg.Server.Mode)
	rdb := cache.NewRedis(cfg.Redis)
	galgame := galgameClient.NewWithKey(cfg.NextMoeAPI.BaseURL, cfg.NextMoeAPI.APIKey).WithRedis(rdb)
	mine := usercache.New(rdb)
	favorites := favorite.New(galgame, mine)

	usrCli := userclient.New(userclient.Config{
		BaseURL:      cfg.OAuth.ServerURL,
		ClientID:     cfg.OAuth.ClientID,
		ClientSecret: cfg.OAuth.ClientSecret,
	})

	mpClient := moemoepoint.New(moemoepoint.Config{
		BaseURL:      cfg.OAuth.ServerURL,
		ClientID:     cfg.OAuth.ClientID,
		ClientSecret: cfg.OAuth.ClientSecret,
	})
	mpAwarder := moemoepoint.NewAwarder(mpClient, db)

	authRepository := authRepo.New(db)
	authSvc := authService.New(authRepository, rdb, cfg.OAuth)
	authHdl := authHandler.New(authSvc, rdb, db, usrCli, mpAwarder)

	settingSvc := settingService.New(db)

	adminRepository := adminRepo.New(db)

	artCfg := cfg.Artifact
	if artCfg.ClientID == "" {
		artCfg.ClientID = cfg.OAuth.ClientID
	}
	if artCfg.ClientSecret == "" {
		artCfg.ClientSecret = cfg.OAuth.ClientSecret
	}
	artCli := artifactclient.New(artifactclient.Config{
		BaseURL:      artCfg.BaseURL,
		ClientID:     artCfg.ClientID,
		ClientSecret: artCfg.ClientSecret,
	})
	if artCli.Configured() {
		slog.Info("artifact client configured", "base_url", artCfg.BaseURL,
			"credentials", credentialSource(cfg.Artifact.ClientID, cfg.Artifact.ClientSecret))
	} else {
		slog.Warn("artifact client NOT configured; resource uploads and download links fail — set KUN_ARTIFACT_SERVICE_BASE_URL + client creds")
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
		DB:           db,
		Client:       storeCli,
		LinkTemplate: cfg.Dlsite.LinkTemplate,
		StaticCoupon: cfg.Dlsite.CouponURL,
	})
	if cfg.Dlsite.Configured() || storeLinks.Configured() {
		slog.Info("dlsite 正版购买入口已启用",
			"short_links", storeLinks.Configured(),
			"template_fallback", cfg.Dlsite.Configured(),
			"static_coupon", cfg.Dlsite.CouponURL != "")
	} else {
		slog.Info("dlsite 正版购买入口未启用 (KUN_DLSITE_LINK_TEMPLATE 与 KUN_STORE_API_KEY 均为空); 游戏页不渲染购买按钮")
	}
	storeStop := storeLinks.Start()

	patchRepository := patchRepo.New(db)
	patchSvc := patchService.New(patchRepository, settingSvc, db, artCli, galgame, favorites, usrCli, mpAwarder, adminRepository)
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
	commentRepository := commentRepo.New(db)
	commentAnchors := communityAnchor.New(galgame, commentRepository)
	communityInboxSvc := communityInbox.New(communityCli, commentAnchors, db)
	commentSvc := commentService.New(communityCli, commentRepository, commentAnchors, usrCli, galgame, db, mpAwarder, adminRepository, communityInboxSvc)
	commentHdl := commentHandler.New(commentSvc, galgame, db)
	communityHdl := communityHandler.NewEngagementHandler(communityEngagement.New(communityCli, commentAnchors, communityInboxSvc))
	followingHdl := communityHandler.NewFollowingHandler(communityFollowing.New(communityCli, usrCli))

	userRepository := userRepo.New(db)
	userSvc := userService.New(userRepository, usrCli, galgame, favorites, db, mpAwarder, commentSvc, communityCli)
	userHdl := userHandler.New(userSvc, galgame, usrCli)

	messageRepository := messageRepo.New(db)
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
			Hide: func(_ context.Context, id int) error {
				return patchRepository.SetResourceStatus(id, 2)
			},
			Remove: func(_ context.Context, id int) error {
				err := patchSvc.DeleteResource(id, 0, true, "内容违规（审核处置）")
				if stderrors.Is(err, patchService.ErrResourceNotFound) {
					return nil
				}
				return err
			},
			Restore: func(_ context.Context, id int) error {
				return patchRepository.RestoreResourceFromModHide(id)
			},
			AuthorID: func(_ context.Context, id int) (int, error) {
				res, err := patchRepository.GetResourceByID(id)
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
	libraryHdl := rating.NewLibraryHandler(rating.NewLibrary(galgame.V2(), galgame, ratingStore))
	ratingMirror := rating.NewMirror(db, galgame.V2(), ratingStore)

	uploadSvc := uploadPkg.New(artCli, db, rdb)
	imgCfg := cfg.ImageService
	if imgCfg.ClientID == "" {
		imgCfg.ClientID = cfg.OAuth.ClientID
	}
	if imgCfg.ClientSecret == "" {
		imgCfg.ClientSecret = cfg.OAuth.ClientSecret
	}
	imgCli := imageclient.New(imageclient.Config{
		BaseURL:      imgCfg.BaseURL,
		CDNBase:      imgCfg.CDNBase,
		ClientID:     imgCfg.ClientID,
		ClientSecret: imgCfg.ClientSecret,
	})
	if imgCli.Configured() {
		slog.Info("image service client configured", "base_url", imgCfg.BaseURL, "cdn_base", imgCfg.CDNBase,
			"credentials", credentialSource(cfg.ImageService.ClientID, cfg.ImageService.ClientSecret))
	} else {
		slog.Warn("image service client NOT configured; image uploads fail and content images lose their dimensions — set KUN_IMAGE_SERVICE_BASE_URL + client creds")
	}

	commonHdl := common.NewHandler(db, galgame, favorites, usrCli, artCli, commentSvc)
	faceHdl := faceHandler.New(faceService.New(faceRepo.New(db), usrCli, imgCli, artCli, cfg.Site.BaseURL))
	uploadHdl := uploadPkg.NewHandler(uploadSvc, imgCli)
	repackSvc := repack.New(db, artCli, uploadSvc)

	markdown.SetContentImageResolver(imgCli.VariantURL)
	markdown.RegisterContentImageHost(imgCfg.CDNBase)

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

	app := newFiber()

	app.Use(recover.New())
	app.Use(middleware.CORS(cfg.CORS))

	provisionBotUser(cfg.BotSubmit, patchSvc)

	permissionSvc := permission.New(db, usrCli)
	if err := permissionSvc.Load(context.Background()); err != nil {
		slog.Error("权限覆盖加载失败，所有角色暂按代码基线授权", "error", err)
	}
	permissionStop := permissionSvc.StartRefresher(time.Minute)

	cronStop := cronJobs.Start(db, galgame, imgCli, commentSvc, communityInboxSvc, ratingMirror, repackSvc, archive.NewSweeper(db, artCli))
	pushStop := startActivityPush(cfg, db, communityCli, galgame)
	platform := platformsettings.New(cfg.OAuth.ServerURL, cfg.OAuth.ClientID, cfg.OAuth.ClientSecret)
	platformStop := platform.Start()
	stopBackground := func() {
		platformStop()
		permissionStop()
		pushStop()
		cronStop()
		storeStop()
	}

	slog.Info("Application initialized")

	return &App{
		Fiber:            app,
		DB:               db,
		RDB:              rdb,
		UserClient:       usrCli,
		Config:           cfg,
		AuthHandler:      authHdl,
		PatchHandler:     patchHdl,
		CommentHandler:   commentHdl,
		CommunityHandler: communityHdl,
		FollowingHandler: followingHdl,
		UserHandler:      userHdl,
		MessageHandler:   messageHdl,
		AdminHandler:     adminHdl,
		CommonHandler:    commonHdl,
		FaceHandler:      faceHdl,
		UploadHandler:    uploadHdl,
		RepackHandler:    repack.NewHandler(repackSvc),
		ArchiveHandler:   archive.NewHandler(db, artCli),
		NormalizeHandler: normalize.NewHandler(normalize.New(db, artCli, uploadSvc)),
		ChatHandler:      chatHdl,
		IMRelay:          im.NewRelay(cfg.Chat.BaseURL),
		AgentRelay:       agent.NewRelay(cfg.Agent.APIBase),
		Platform:         platform,
		AgentMCP: agentmcp.Handler(agentmcp.Deps{
			Profiles: authSvc,
			Store:    &agentmcp.DBStore{DB: db, Catalog: galgame},
		}),
		DocHandler:     docHdl,
		TrustHandler:   trustHdl,
		RatingHandler:  ratingHdl,
		LibraryHandler: libraryHdl,
		PermHandler:    permission.NewHandler(permissionSvc),
		CronStop:       stopBackground,
	}
}

func startActivityPush(cfg *config.Config, db *gorm.DB, community *communityclient.Client, galgame *galgameClient.Client) func() {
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

// globalErrorHandler speaks whichever error language the path belongs to.
// Without the face branch an unrouted /v2/moyu path would answer in the site's
// house envelope -- exactly the second error dialect the face exists to avoid.
func globalErrorHandler(c fiber.Ctx, err error) error {
	if prob, ok := err.(*problem.Problem); ok {
		return problem.Write(c, prob)
	}
	if appErr, ok := err.(*errors.AppError); ok {
		if face.IsPath(c.Path()) {
			return problem.Write(c, faceProblem(appErr.HTTPStatus, appErr.Message))
		}
		return response.Error(c, appErr)
	}
	if fe, ok := err.(*fiber.Error); ok {
		if face.IsPath(c.Path()) {
			return problem.Write(c, faceProblem(fe.Code, fe.Message))
		}
		// An unrouted path or a wrong method used to fall through to the 500
		// below: scanners and stale clients filled the log with "Unhandled
		// error" at ERROR and read the site's answer as a server fault.
		if fe.Code < fiber.StatusInternalServerError {
			return response.Error(c, errors.New(fe.Code*100, fe.Message, fe.Code))
		}
	}

	slog.Error("Unhandled error", "error", err, "method", c.Method(), "path", c.Path())
	if face.IsPath(c.Path()) {
		return problem.WriteCode(c, problem.CodeInternalError, "")
	}
	return response.Error(c, errors.ErrInternal(""))
}

func faceProblem(status int, detail string) *problem.Problem {
	switch status {
	case fiber.StatusNotFound:
		return problem.New(problem.CodeNotFound, detail)
	case fiber.StatusMethodNotAllowed:
		return problem.New(problem.CodeMethodNotAllowed, detail)
	case fiber.StatusBadRequest:
		return problem.New(problem.CodeInvalidParameter, detail)
	case fiber.StatusServiceUnavailable:
		return problem.New(problem.CodeServiceUnavailable, detail)
	default:
		return problem.New(problem.CodeInternalError, detail)
	}
}
