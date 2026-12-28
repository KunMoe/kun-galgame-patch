package app

import (
	"net/http"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	adminHandler "kun-galgame-patch-api/internal/platform/admin/handler"
	"kun-galgame-patch-api/internal/platform/agent"
	"kun-galgame-patch-api/internal/platform/archive"
	authHandler "kun-galgame-patch-api/internal/platform/auth/handler"
	"kun-galgame-patch-api/internal/platform/browse"
	chatHandler "kun-galgame-patch-api/internal/platform/chat/handler"
	commentHandler "kun-galgame-patch-api/internal/platform/comment/handler"
	communityHandler "kun-galgame-patch-api/internal/platform/community/handler"
	docHandler "kun-galgame-patch-api/internal/platform/doc/handler"
	"kun-galgame-patch-api/internal/platform/envconfig"
	"kun-galgame-patch-api/internal/platform/face"
	faceHandler "kun-galgame-patch-api/internal/platform/face/handler"
	"kun-galgame-patch-api/internal/platform/history"
	"kun-galgame-patch-api/internal/platform/im"
	messageHandler "kun-galgame-patch-api/internal/platform/message/handler"
	"kun-galgame-patch-api/internal/platform/normalize"
	patchHandler "kun-galgame-patch-api/internal/platform/patch/handler"
	"kun-galgame-patch-api/internal/platform/permission"
	"kun-galgame-patch-api/internal/platform/rating"
	"kun-galgame-patch-api/internal/platform/repack"
	trustHandler "kun-galgame-patch-api/internal/platform/trust/handler"
	"kun-galgame-patch-api/internal/platform/upload"
	userHandler "kun-galgame-patch-api/internal/platform/user/handler"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/response"

	"github.com/danielgtaylor/huma/v2"
)

// domains is every handler the site API publishes. The zero value registers the
// same operations and serves none, which is all the OpenAPI document needs.
type domains struct {
	auth        *authHandler.AuthHandler
	patches     *patchHandler.PatchHandler
	comments    *commentHandler.Handler
	walls       *communityHandler.EngagementHandler
	following   *communityHandler.FollowingHandler
	users       *userHandler.UserHandler
	messages    *messageHandler.MessageHandler
	admin       *adminHandler.AdminHandler
	browse      *browse.Handler
	uploads     *upload.Handler
	archives    *archive.Handler
	chat        *chatHandler.ChatHandler
	docs        *docHandler.DocHandler
	trust       *trustHandler.TrustHandler
	ratings     *rating.Handler
	libraries   *rating.LibraryHandler
	history     *history.Handler
	permissions *permission.Handler
	variables   *envconfig.Handler
	features    *agent.Features
	bot         *botLane
}

// botLane is nil unless both of its variables are set.
type botLane struct {
	key       string
	patches   *patchHandler.Bot
	uploads   *upload.Bot
	repacks   *repack.Handler
	normalize *normalize.Handler
}

func (d domains) register(r httpapi.Router) {
	defer r.Seal()

	d.auth.Register(r)
	d.permissions.Register(r)
	d.browse.Register(r)
	d.patches.Register(r)
	d.archives.Register(r)
	d.comments.Register(r)
	d.ratings.Register(r)
	d.libraries.Register(r)
	d.users.Register(r)
	d.walls.Register(r)
	d.following.Register(r)
	d.messages.Register(r)
	d.history.Register(r)
	d.chat.Register(r)
	d.uploads.Register(r)
	d.docs.Register(r)
	d.trust.Register(r)
	d.features.Register(r)

	admin := r.Tag("admin").User().NeedAny(perm.InGroup(perm.GroupAdmin)...)
	d.admin.RegisterAdmin(admin)
	d.comments.RegisterAdmin(admin)
	d.uploads.RegisterAdmin(admin)
	d.variables.RegisterAdmin(admin)
	d.trust.RegisterAdmin(admin)
	d.permissions.RegisterAdmin(admin)
	d.docs.RegisterAdmin(admin)

	if d.bot != nil {
		bot := r.Tag("bot").Bot(d.bot.key)
		d.bot.patches.Register(bot)
		d.bot.uploads.Register(bot)
		d.bot.repacks.Register(bot)
		d.bot.normalize.Register(bot)
	}
}

func newHandler(cors config.CORSConfig, guard *middleware.Guard, api domains, public *faceHandler.Handler, chat *im.Relay, assistant *agent.Relay, traffic *middleware.Traffic) http.Handler {
	mux := httpapi.NewMux(refuse, httpapi.Literals...)
	api.register(httpapi.New(mux, guard))
	mux.Handle(httpapi.Prefix+"/im/{path...}", guard.UserHTTP(http.HandlerFunc(chat.Forward)))
	assistant.Mount(mux, guard)
	mux.HandleFunc("GET "+hikariPath, browse.HikariRetired)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	// The public developer-platform face sits outside /api/v1: the gateway
	// forwards the public prefix unrewritten, so it is mounted verbatim.
	public.Mount(mux)

	return traffic.Wrap(middleware.Request(middleware.Recover(func(w http.ResponseWriter, r *http.Request) {
		refuse(w, r, http.StatusInternalServerError)
	})(corsByPath(cors, mux))))
}

const hikariPath = httpapi.Prefix + "/hikari"

// Two paths bring their own policy. The retired partner endpoint answers an
// allowlist by regex; the developer-platform face answers any origin and sends
// no credentials, which the site's policy cannot express at the same time.
func corsByPath(cfg config.CORSConfig, next http.Handler) http.Handler {
	site, hikari, public := middleware.SiteCORS(cfg).Wrap(next), middleware.HikariCORS().Wrap(next), faceHandler.CORS().Wrap(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case face.IsPath(r.URL.Path):
			public.ServeHTTP(w, r)
		case r.URL.Path == hikariPath:
			hikari.ServeHTTP(w, r)
		default:
			site.ServeHTTP(w, r)
		}
	})
}

// refuse speaks whichever error language the path belongs to.
func refuse(w http.ResponseWriter, r *http.Request, status int) {
	switch {
	case face.IsPath(r.URL.Path):
		faceHandler.Refuse(w, r, status)
	case status == http.StatusInternalServerError:
		response.Write(w, errors.ErrInternal(""))
	default:
		response.Write(w, errors.New(status*100, http.StatusText(status), status))
	}
}

// OpenAPI is the site API's document, bot lane included, built without serving
// anything.
func OpenAPI() *huma.OpenAPI {
	r := httpapi.New(httpapi.NewMux(refuse, httpapi.Literals...), &middleware.Guard{})
	domains{bot: &botLane{}}.register(r)
	return r.API().OpenAPI()
}
