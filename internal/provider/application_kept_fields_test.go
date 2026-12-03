package provider_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/jarcoal/httpmock"
)

// The real GET .../applications/{app} (get-app-details) returns neither
// composeDefinition nor database. Read must keep the configured values, so
// the plan after create and after a refresh is empty.
func TestAccApplicationResource_ComposeAndDatabaseSurviveRefresh(t *testing.T) {
	org, appName := "test-org", "kept-app"
	base := "https://dashboard.quantcdn.io/api/v3"
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	deleted := false
	details := map[string]interface{}{
		"appName": appName, "organisation": org, "status": "ACTIVE",
		// The real get-app-details shape: no minCapacity or maxCapacity.
		"runningCount": 1, "desiredCount": 1, "metadata": map[string]interface{}{}, "metadataAvailable": true,
		"containerNames": []string{"web"}, "databaseInstanceIdentifier": "db-1",
	}
	httpmock.RegisterNoResponder(httpmock.NewStringResponder(404, "Not Found"))
	httpmock.RegisterResponder("POST", fmt.Sprintf("%s/organizations/%s/applications", base, org),
		httpmock.NewJsonResponderOrPanic(201, details))
	httpmock.RegisterResponder("GET", fmt.Sprintf("%s/organizations/%s/applications/%s", base, org, appName),
		func(*http.Request) (*http.Response, error) {
			if deleted {
				return httpmock.NewStringResponse(404, "Not Found"), nil
			}
			return httpmock.NewJsonResponse(200, details)
		})
	httpmock.RegisterResponder("DELETE", fmt.Sprintf("%s/organizations/%s/applications/%s", base, org, appName),
		func(*http.Request) (*http.Response, error) {
			deleted = true
			return httpmock.NewStringResponse(200, ""), nil
		})

	config := testAccApplicationResourceConfig(org, appName, 1, 1)
	config = strings.TrimSuffix(strings.TrimRight(config, "\n"), "}") + `  database = {
    engine         = "postgres"
    instance_class = "db.t4g.micro"
  }
}
`
	resized := strings.Replace(config, `"db.t4g.micro"`, `"db.t4g.small"`, 1)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("quant_application.test", "compose_definition.task_cpu", "256"),
					resource.TestCheckResourceAttr("quant_application.test", "compose_definition.containers.0.name", "web"),
					resource.TestCheckResourceAttr("quant_application.test", "database.engine", "postgres"),
					resource.TestCheckResourceAttr("quant_application.test", "database.instance_class", "db.t4g.micro"),
				),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// A changed create-only value on an existing application: an
				// in-place update (never a replace, which deletes the
				// application), with a warning that the platform does not change.
				Config: resized,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("quant_application.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr("quant_application.test", "database.instance_class", "db.t4g.small"),
			},
			{
				Config: resized,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}
