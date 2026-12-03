package provider_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/jarcoal/httpmock"
)

// verifiedBotsAPI is a bot challenge endpoint that treats
// robot_challenge_verified_bots as the portal does: every category defaults to
// allow, a write changes only the categories it sends, and a read returns all five.
type verifiedBotsAPI struct {
	bots map[string]interface{}
	sent []map[string]interface{}
}

func (a *verifiedBotsAPI) rule() map[string]interface{} {
	return map[string]interface{}{
		"uuid": "55555555-5555-4555-a555-555555555555", "rule_id": "55555555-5555-4555-a555-555555555555",
		"name": "bots", "domain": []string{"example.com"}, "url": []string{"/login"}, "action": "bot_challenge",
		"action_config": map[string]interface{}{
			"robot_challenge_type": "invisible", "robot_challenge_verification_ttl": 10800,
			"robot_challenge_challenge_ttl": 30, "robot_challenge_verified_bots": a.bots,
		},
		"disabled": false, "ip": "any", "method": "any", "country": "any", "weight": 0,
	}
}

func (a *verifiedBotsAPI) write(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	var b map[string]interface{}
	_ = json.Unmarshal(body, &b)
	vb, _ := b["robot_challenge_verified_bots"].(map[string]interface{})
	a.sent = append(a.sent, vb)
	for k, v := range vb {
		a.bots[k] = v
	}
	return httpmock.NewJsonResponse(200, a.rule())
}

func verifiedBotsConfig(bots string) string {
	return fmt.Sprintf(`
provider "quant" {
  bearer       = "testtoken"
  organization = "test-org"
}

resource "quant_rule_bot_challenge" "test" {
  project              = "default"
  name                 = "bots"
  domain               = ["example.com"]
  url                  = ["/login"]
  robot_challenge_type = "invisible"
  robot_challenge_verified_bots = {
%s  }
}
`, bots)
}

func TestAccRuleBotChallenge_VerifiedBots(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	api := &verifiedBotsAPI{bots: map[string]interface{}{
		"search": "allow", "ai_search": "allow", "preview": "allow", "monitor": "allow", "other": "allow",
	}}
	base := "https://dashboard.quantcdn.io/api/v2/organizations/test-org/projects/default/rules/bot-challenge"
	one := base + "/55555555-5555-4555-a555-555555555555"
	httpmock.RegisterNoResponder(httpmock.NewStringResponder(404, "Not Found"))
	httpmock.RegisterResponder("POST", base, api.write)
	httpmock.RegisterResponder("PATCH", one, api.write)
	httpmock.RegisterResponder("GET", one, func(*http.Request) (*http.Response, error) {
		return httpmock.NewJsonResponse(200, api.rule())
	})
	httpmock.RegisterResponder("DELETE", one, httpmock.NewStringResponder(204, ""))

	lastSent := func(key, want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := api.sent[len(api.sent)-1][key]; got != want {
				return fmt.Errorf("last request %s = %v, want %s", key, got, want)
			}
			return nil
		}
	}
	const name = "quant_rule_bot_challenge.test"
	blockSearch := verifiedBotsConfig("    search  = \"block\"\n    monitor = \"challenge\"\n")
	blockSearchOnly := verifiedBotsConfig("    search = \"block\"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: blockSearch,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "robot_challenge_verified_bots.search", "block"),
					resource.TestCheckResourceAttr(name, "robot_challenge_verified_bots.monitor", "challenge"),
					resource.TestCheckResourceAttr(name, "robot_challenge_verified_bots.preview", "allow"),
					lastSent("search", "block"),
				),
			},
			{
				Config: blockSearch,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// monitor removed from the configuration: back to allow.
				Config: blockSearchOnly,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "robot_challenge_verified_bots.monitor", "allow"),
					lastSent("monitor", "allow"),
				),
			},
			{
				Config: blockSearchOnly,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}
