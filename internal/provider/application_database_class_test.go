package provider_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func appDatabasePlanConfig(database string) string {
	return fmt.Sprintf(`
provider "quant" {
  organization = "test-org"
  bearer       = "testtoken"
}

resource "quant_application" "test" {
  app_name = "test-app"
  compose_definition = {
    architecture = "X86_64"
    task_cpu     = 256
    task_memory  = 512
    containers = [
      {
        name = "web"
        image_reference = {
          type       = "external"
          identifier = "nginx:latest"
        }
        exposed_ports = [80]
      }
    ]
  }
  database = %s
}
`, database)
}

// The generated schema gave instance_class, storage_gb and multi_az RDS
// defaults, so every aurora-serverless plan failed the class check (and would
// have sent RDS sizes). The staging E2E found it.
func TestApplicationDatabase_ServerlessPlanHasNoRDSDefaults(t *testing.T) {
	db := tfjsonpath.New("database")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             appDatabasePlanConfig(`{ engine = "postgres", class = "aurora-serverless", max_acu = 2 }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{
					plancheck.ExpectUnknownValue("quant_application.test", db.AtMapKey("instance_class")),
					plancheck.ExpectUnknownValue("quant_application.test", db.AtMapKey("storage_gb")),
					plancheck.ExpectUnknownValue("quant_application.test", db.AtMapKey("multi_az")),
				}},
			},
			{
				Config:      appDatabasePlanConfig(`{ class = "aurora-serverless", storage_gb = 40 }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`storage_gb applies to class rds-instance only`),
			},
			{
				Config:      appDatabasePlanConfig(`{ engine = "postgres", max_acu = 4 }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`max_acu applies to class aurora-serverless only`),
			},
		},
	})
}
