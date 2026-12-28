package agent

import (
	"context"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/platformsettings"
)

type Settings interface {
	Bool(key string) bool
}

// Features answers which optional faces the web should show. The assistant's
// switch is infra's agent.enabled for this site, so turning it on in the admin
// needs no redeploy here; a relay with no upstream keeps the entrances hidden.
type Features struct {
	settings Settings
	relay    *Relay
}

func NewFeatures(settings Settings, relay *Relay) *Features {
	return &Features{settings: settings, relay: relay}
}

type features struct {
	AgentEnabled bool `json:"agent_enabled"`
}

func (f *Features) Register(r httpapi.Router) {
	httpapi.Get(r.Tag("site"), "/site/features", "Which optional parts of the site are switched on", f.Read)
}

func (f *Features) Read(context.Context, *struct{}) (*features, error) {
	return &features{AgentEnabled: f.relay.Configured() && f.settings.Bool(platformsettings.AgentEnabled)}, nil
}
