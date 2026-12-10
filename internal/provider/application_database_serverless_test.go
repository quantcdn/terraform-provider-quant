package provider_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// serverless makes the fake database an Aurora Serverless cluster.
func (f *appDbFake) serverless() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = map[string]any{
		"instanceId": "acme-api-db", "role": "active", "status": "active", "engine": "postgres",
		"class": "aurora-serverless", "rdsStatus": "available",
		"minAcu": 0, "maxAcu": 2, "secondsUntilAutoPause": 300,
	}
}

func TestApplicationDatabase_ServerlessAdoptResizeImport(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")
	f.serverless()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Adopt with no size set: the ACU values are read, the RDS fields stay null.
				Config: appDbConfig("acme", ``),
				Check: resource.ComposeTestCheckFunc(
					checkPatches(f, 0),
					resource.TestCheckResourceAttr(appDbRes, "min_acu", "0"),
					resource.TestCheckResourceAttr(appDbRes, "max_acu", "2"),
					resource.TestCheckResourceAttr(appDbRes, "seconds_until_auto_pause", "300"),
					resource.TestCheckNoResourceAttr(appDbRes, "instance_class"),
					resource.TestCheckNoResourceAttr(appDbRes, "storage_gb"),
					resource.TestCheckNoResourceAttr(appDbRes, "multi_az"),
				),
			},
			{
				// Only the changed ACU fields go in the body, with no applyImmediately.
				Config: appDbConfig("acme", `
  max_acu                  = 4.5
  seconds_until_auto_pause = 600`),
				Check: resource.ComposeTestCheckFunc(
					checkPatches(f, 1),
					checkLastPatch(t, f, "acme-api-db", map[string]any{"maxAcu": 4.5, "secondsUntilAutoPause": float64(600)}),
					resource.TestCheckResourceAttr(appDbRes, "max_acu", "4.5"),
				),
			},
			{
				Config: appDbConfig("acme", `
  max_acu                  = 4.5
  seconds_until_auto_pause = 600`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            checkPatches(f, 1),
			},
			{
				ResourceName:      appDbRes,
				ImportState:       true,
				ImportStateId:     "acme/api",
				ImportStateVerify: true, ImportStateVerifyIdentifierAttribute: "application",
			},
		},
	})
}

func TestApplicationDatabase_ServerlessRefusesRDSFields(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")
	f.serverless()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Create: refused before any PATCH.
				Config:      appDbConfig("acme", `storage_gb = 40`),
				ExpectError: regexp.MustCompile(`storage_gb applies to an RDS instance only`),
			},
			{Config: appDbConfig("acme", `max_acu = 2`), Check: checkPatches(f, 0)},
			{
				// Update: the plan fails.
				Config:      appDbConfig("acme", `instance_class = "db.t4g.small"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`instance_class applies to an RDS instance only`),
			},
		},
	})
}

func TestApplicationDatabase_RDSRefusesServerlessFields(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appDbConfig("acme", `instance_class = "db.t4g.micro"`),
				Check: resource.ComposeTestCheckFunc(
					checkPatches(f, 0),
					resource.TestCheckNoResourceAttr(appDbRes, "max_acu"),
					resource.TestCheckNoResourceAttr(appDbRes, "min_acu"),
				),
			},
			{
				Config:      appDbConfig("acme", `max_acu = 4`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`max_acu applies to an Aurora Serverless cluster only`),
			},
		},
	})
}
