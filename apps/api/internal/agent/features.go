package agent

import (
	"kun-galgame-patch-api/pkg/platformsettings"
	"kun-galgame-patch-api/pkg/response"

	"github.com/gofiber/fiber/v3"
)

type Settings interface {
	Bool(key string) bool
}

// Features answers which optional faces the web should show. The assistant's
// switch is infra's agent.enabled for this site, so turning it on in the admin
// needs no redeploy here; a relay with no upstream keeps the entrances hidden.
func Features(settings Settings, relay *Relay) fiber.Handler {
	return func(c fiber.Ctx) error {
		return response.OK(c, fiber.Map{
			"agent_enabled": relay.baseURL != "" && settings.Bool(platformsettings.AgentEnabled),
		})
	}
}
