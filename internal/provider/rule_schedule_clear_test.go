package provider

import (
	"encoding/json"
	"strings"
	"testing"

	quantadmingo "github.com/quantcdn/quant-admin-go/v4"
)

// Both request shapes send "schedule":null: the nullable one (redirect) and
// the allOf ones without SetScheduleNil (auth, bot challenge, header, serve static).
func TestClearRuleSchedule_SendsNull(t *testing.T) {
	reqs := map[string]ruleScheduleRequest{
		"redirect":      quantadmingo.NewV2RuleRedirectRequestWithDefaults(),
		"proxy":         quantadmingo.NewV2RuleProxyRequestWithDefaults(),
		"auth":          quantadmingo.NewV2RuleAuthRequestWithDefaults(),
		"bot_challenge": quantadmingo.NewV2RuleBotChallengeRequestWithDefaults(),
		"header":        quantadmingo.NewV2RuleHeaderRequestWithDefaults(),
		"serve_static":  quantadmingo.NewV2RuleServeStaticRequestWithDefaults(),
	}
	for name, req := range reqs {
		clearRuleSchedule(req)
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(string(b), `"schedule":null`) {
			t.Errorf("%s: body %s has no \"schedule\":null", name, b)
		}
	}
}
