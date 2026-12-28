package agent

import (
	"net/http"
	"testing"

	"kun-galgame-patch-api/internal/testutil"
	"kun-galgame-patch-api/pkg/platformsettings"
)

type fixedSettings map[string]bool

func (s fixedSettings) Bool(key string) bool { return s[key] }

func TestFeaturesFollowAgentEnabledAndTheRelay(t *testing.T) {
	var unread *platformsettings.Client
	on := fixedSettings{platformsettings.AgentEnabled: true}
	for _, tc := range []struct {
		name     string
		settings Settings
		origin   string
		want     bool
	}{
		{"enabled", on, "http://agent", true},
		{"disabled in infra", fixedSettings{}, "http://agent", false},
		{"no upstream", on, "", false},
		{"settings never read", unread, "http://agent", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ta := testutil.NewTestApp(t)
			NewFeatures(tc.settings, NewRelay(tc.origin)).Register(ta.Router)
			got := testutil.ParseResponse(t, ta.Request(t, http.MethodGet, "/site/features", "", ""))
			if data, _ := got.Data.(map[string]any); got.Code != 0 || data["agent_enabled"] != tc.want {
				t.Errorf("answered %+v, want agent_enabled %v", got, tc.want)
			}
		})
	}
}
