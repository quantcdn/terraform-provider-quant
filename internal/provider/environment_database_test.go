package provider_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/jarcoal/httpmock"
)

// database.copy_from goes in the create body only. The API does not return
// it, so the state keeps the configured value and the next plan is empty.
func TestAccEnvironmentResource_DatabaseCopyFrom(t *testing.T) {
	org, app, envName := "test-org", "test-app", "staging"
	mockEnvironmentServer(t, org, app, envName)
	defer httpmock.DeactivateAndReset()

	var sent map[string]interface{}
	httpmock.RegisterResponder("POST",
		fmt.Sprintf("https://dashboard.quantcdn.io/api/v3/organizations/%s/applications/%s/environments", org, app),
		func(req *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(req.Body)
			_ = json.Unmarshal(body, &sent)
			return httpmock.NewJsonResponse(200, environmentResponse)
		})

	base := testAccEnvironmentResourceConfig(org, app, envName, 1, 2)
	config := strings.TrimSuffix(strings.TrimRight(base, "\n"), "}") + `  database = {
    copy_from = {
      source_environment = "production"
      mtk_config         = "cmV3cml0ZTogW10K"
    }
  }
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("quant_environment.test", "database.copy_from.source_environment", "production"),
					func(*terraform.State) error {
						db, _ := sent["database"].(map[string]interface{})
						cf, _ := db["copyFrom"].(map[string]interface{})
						if cf["sourceEnvironment"] != "production" || cf["mtkConfig"] != "cmV3cml0ZTogW10K" {
							return fmt.Errorf("create body database = %v", sent["database"])
						}
						return nil
					},
				),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}
