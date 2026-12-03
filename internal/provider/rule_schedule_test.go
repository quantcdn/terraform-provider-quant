package provider_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/jarcoal/httpmock"
)

// scheduleRuleAPI is an auth rule endpoint that treats schedule as the portal
// does: it stores the normalised form (lower-case days, weekly and once always
// lists), keeps it when a PATCH omits the key, and clears it on null.
type scheduleRuleAPI struct {
	schedule interface{}
	bodies   []map[string]interface{}
}

func (a *scheduleRuleAPI) rule() map[string]interface{} {
	return map[string]interface{}{
		"uuid": "44444444-4444-4444-a444-444444444444", "rule_id": "44444444-4444-4444-a444-444444444444",
		"name": "sched", "domain": []string{"example.com"}, "url": []string{"/admin/*"}, "action": "auth",
		"action_config": map[string]interface{}{"auth_user": "admin", "auth_pass": "secret"},
		"disabled":      false, "ip": "any", "method": "any", "country": "any", "weight": 0,
		"schedule": a.schedule,
	}
}

func (a *scheduleRuleAPI) write(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	var b map[string]interface{}
	_ = json.Unmarshal(body, &b)
	a.bodies = append(a.bodies, b)
	if s, ok := b["schedule"]; ok {
		a.schedule = normaliseSchedule(s)
	}
	return httpmock.NewJsonResponse(200, a.rule())
}

func normaliseSchedule(s interface{}) interface{} {
	m, ok := s.(map[string]interface{})
	if !ok {
		return nil
	}
	weekly, _ := m["weekly"].([]interface{})
	for _, w := range weekly {
		wm := w.(map[string]interface{})
		days := wm["days"].([]interface{})
		for i, d := range days {
			days[i] = strings.ToLower(d.(string))
		}
	}
	once, _ := m["once"].([]interface{})
	return map[string]interface{}{
		"timezone": m["timezone"], "mode": m["mode"],
		"weekly": append([]interface{}{}, weekly...), "once": append([]interface{}{}, once...),
	}
}

func (a *scheduleRuleAPI) register(org, project string) {
	base := fmt.Sprintf("https://dashboard.quantcdn.io/api/v2/organizations/%s/projects/%s/rules/auth", org, project)
	one := base + "/44444444-4444-4444-a444-444444444444"
	httpmock.RegisterNoResponder(httpmock.NewStringResponder(404, "Not Found"))
	httpmock.RegisterResponder("POST", base, a.write)
	httpmock.RegisterResponder("PATCH", one, a.write)
	httpmock.RegisterResponder("GET", one, func(*http.Request) (*http.Response, error) {
		return httpmock.NewJsonResponse(200, a.rule())
	})
	httpmock.RegisterResponder("DELETE", one, httpmock.NewStringResponder(204, ""))
}

func scheduleRuleConfig(schedule string) string {
	return fmt.Sprintf(`
provider "quant" {
  bearer       = "testtoken"
  organization = "test-org"
}

resource "quant_rule_auth" "test" {
  project   = "default"
  name      = "sched"
  domain    = ["example.com"]
  url       = ["/admin/*"]
  auth_user = "admin"
  auth_pass = "secret"
%s}
`, schedule)
}

const weekdaySchedule = `  schedule = {
    timezone = "Australia/Melbourne"
    mode     = "active_during"
    weekly = [
      { days = ["mon", "fri"], start = "09:00", end = "17:00" }
    ]
  }
`

// A schedule round-trips with an empty plan (the API returns once as [], read
// as null), and removing it from the configuration sends schedule: null. The
// auth request has no SetScheduleNil, so this also covers the
// AdditionalProperties path.
func TestAccRuleSchedule_SetKeepClear(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	api := &scheduleRuleAPI{}
	api.register("test-org", "default")

	lastBodyHasNullSchedule := func(*terraform.State) error {
		b := api.bodies[len(api.bodies)-1]
		if v, ok := b["schedule"]; !ok || v != nil {
			return fmt.Errorf("last request schedule = %v (present %v), want null", v, ok)
		}
		return nil
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: scheduleRuleConfig(weekdaySchedule),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("quant_rule_auth.test", "schedule.mode", "active_during"),
					resource.TestCheckResourceAttr("quant_rule_auth.test", "schedule.weekly.0.days.1", "fri"),
					resource.TestCheckNoResourceAttr("quant_rule_auth.test", "schedule.once"),
				),
			},
			{
				Config: scheduleRuleConfig(weekdaySchedule),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: scheduleRuleConfig(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("quant_rule_auth.test", "schedule.mode"),
					lastBodyHasNullSchedule,
				),
			},
			{
				Config: scheduleRuleConfig(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestAccRuleSchedule_UpperCaseDayFailsThePlan(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	(&scheduleRuleAPI{}).register("test-org", "default")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      scheduleRuleConfig(strings.Replace(weekdaySchedule, `"mon"`, `"Mon"`, 1)),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`value must be one of`),
		}},
	})
}
