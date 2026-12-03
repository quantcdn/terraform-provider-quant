package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"

	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_rule_bot_challenge"
)

// robot_challenge_verified_bots (API 4.39): what a verified bot of each
// category gets. The API treats an omitted category as allow on create and
// keeps it on a PATCH, and it always returns all five.

// verifiedBotsDefault is the API's value for a category that is not set.
const verifiedBotsDefault = "allow"

var verifiedBotsCategories = []string{"search", "ai_search", "preview", "monitor", "other"}

// defaultVerifiedBots gives each category the API default, so that a category
// removed from the configuration goes back to allow instead of keeping the
// value it had.
func defaultVerifiedBots(attrs map[string]schema.Attribute) {
	vb, ok := attrs["robot_challenge_verified_bots"].(schema.SingleNestedAttribute)
	if !ok {
		return
	}
	for _, name := range verifiedBotsCategories {
		if a, ok := vb.Attributes[name].(schema.StringAttribute); ok {
			a.Default = stringdefault.StaticString(verifiedBotsDefault)
			vb.Attributes[name] = a
		}
	}
	attrs["robot_challenge_verified_bots"] = vb
}

// setVerifiedBots sends the known categories.
func setVerifiedBots(rule *resource_rule_bot_challenge.RuleBotChallengeModel, req *quantadmingo.V2RuleBotChallengeRequest) {
	v := rule.RobotChallengeVerifiedBots
	if !isKnown(v) {
		return
	}
	out := quantadmingo.NewV2RuleBotChallengeActionRobotChallengeVerifiedBots()
	setters := []struct {
		value types.String
		set   func(string)
	}{
		{v.Search, out.SetSearch}, {v.AiSearch, out.SetAiSearch}, {v.Preview, out.SetPreview},
		{v.Monitor, out.SetMonitor}, {v.Other, out.SetOther},
	}
	for _, s := range setters {
		if isKnown(s.value) {
			s.set(s.value.ValueString())
		}
	}
	req.SetRobotChallengeVerifiedBots(*out)
}

// verifiedBotsFromAPI reads the five categories from the action config.
func verifiedBotsFromAPI(ctx context.Context, action quantadmingo.V2RuleBotChallengeAction) (resource_rule_bot_challenge.RobotChallengeVerifiedBotsValue, diag.Diagnostics) {
	vb, ok := action.GetRobotChallengeVerifiedBotsOk()
	if !ok || vb == nil {
		return resource_rule_bot_challenge.NewRobotChallengeVerifiedBotsValueNull(), nil
	}
	values := map[string]*string{
		"search": vb.Search, "ai_search": vb.AiSearch, "preview": vb.Preview,
		"monitor": vb.Monitor, "other": vb.Other,
	}
	attrs := make(map[string]attr.Value, len(values))
	for name, p := range values {
		attrs[name] = types.StringValue(verifiedBotsDefault)
		if p != nil {
			attrs[name] = types.StringValue(*p)
		}
	}
	return resource_rule_bot_challenge.NewRobotChallengeVerifiedBotsValue(
		resource_rule_bot_challenge.RobotChallengeVerifiedBotsValue{}.AttributeTypes(ctx), attrs)
}
