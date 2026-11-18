package agent

import (
	"net/http"
	"testing"

	"kun-galgame-patch-api/pkg/platformsettings"

	"github.com/gofiber/fiber/v3"
)

type fixedSettings map[string]bool

func (s fixedSettings) Bool(key string) bool { return s[key] }

func TestFeaturesFollowAgentEnabledAndTheRelay(t *testing.T) {
	cases := []struct {
		name    string
		on      bool
		baseURL string
		want    string
	}{
		{"enabled", true, "http://agent", `{"agent_enabled":true}`},
		{"disabled in infra", false, "http://agent", `{"agent_enabled":false}`},
		{"no upstream", true, "", `{"agent_enabled":false}`},
	}
	for _, tc := range cases {
		app := fiber.New()
		app.Get("/api/v1/site/features", Features(fixedSettings{platformsettings.AgentEnabled: tc.on}, NewRelay(tc.baseURL)))
		resp, env := do(t, app, http.MethodGet, "/api/v1/site/features", "")
		if resp.StatusCode != http.StatusOK || env.Code != 0 || string(env.Data) != tc.want {
			t.Fatalf("%s: status %d env %+v", tc.name, resp.StatusCode, env)
		}
	}

	var unread *platformsettings.Client
	app := fiber.New()
	app.Get("/api/v1/site/features", Features(unread, NewRelay("http://agent")))
	if _, env := do(t, app, http.MethodGet, "/api/v1/site/features", ""); string(env.Data) != `{"agent_enabled":false}` {
		t.Fatalf("unread settings: env %+v", env)
	}
}
