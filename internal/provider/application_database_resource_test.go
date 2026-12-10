package provider_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/jarcoal/httpmock"
)

const appDbRes = "quant_application_database.test"

// appDbFake is the database API of one application. active is nil when the
// application has no database. A PATCH puts the change in
// pendingModifications, as RDS reports an accepted resize; settle applies it.
type appDbFake struct {
	mu          sync.Mutex
	active      map[string]any
	patches     []patchCall
	deletes     int
	patchStatus int
	patchBody   any
}

type patchCall struct {
	instanceID string
	body       map[string]any
}

func mockAppDbServer(t *testing.T, org, app string) *appDbFake {
	t.Helper()
	f := &appDbFake{active: map[string]any{
		"instanceId": "acme-api-db", "role": "active", "status": "active", "engine": "postgres",
		"rdsStatus": "available", "instanceClass": "db.t4g.micro", "storageGb": 20, "multiAz": false,
	}}
	httpmock.Activate()
	t.Cleanup(httpmock.DeactivateAndReset)
	base := fmt.Sprintf("https://dashboard.quantcdn.io/api/v3/organizations/%s/applications/%s/database", org, app)
	httpmock.RegisterNoResponder(func(req *http.Request) (*http.Response, error) {
		t.Logf("Unhandled Request: %s %s", req.Method, req.URL)
		return httpmock.NewStringResponse(404, "Not Found"), nil
	})
	httpmock.RegisterResponder("GET", base, func(*http.Request) (*http.Response, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return httpmock.NewJsonResponse(200, map[string]any{"orgName": org, "appName": app, "active": f.active, "next": nil, "previous": nil})
	})
	httpmock.RegisterRegexpResponder("PATCH", regexp.MustCompile(regexp.QuoteMeta(base)+`/([^/]+)$`), f.patch)
	httpmock.RegisterRegexpResponder("DELETE", regexp.MustCompile(regexp.QuoteMeta(base)+`/.*`), func(*http.Request) (*http.Response, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.deletes++
		return httpmock.NewJsonResponse(200, map[string]any{"status": "deleted"})
	})
	return f
}

func (f *appDbFake) patch(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := io.ReadAll(req.Body)
	body := map[string]any{}
	_ = json.Unmarshal(raw, &body)
	id := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
	f.patches = append(f.patches, patchCall{instanceID: id, body: body})
	if f.patchStatus != 0 {
		return httpmock.NewJsonResponse(f.patchStatus, f.patchBody)
	}
	if f.active == nil || f.active["instanceId"] != id {
		return httpmock.NewJsonResponse(404, map[string]any{"message": "not a database of this application"})
	}
	// A serverless cluster resizes at once and has no pending values.
	for _, k := range []string{"minAcu", "maxAcu", "secondsUntilAutoPause"} {
		if v, ok := body[k]; ok {
			f.active[k] = v
		}
	}
	pending := map[string]any{}
	for _, k := range []string{"instanceClass", "storageGb", "multiAz"} {
		if v, ok := body[k]; ok {
			pending[k] = v
		}
	}
	f.active["pendingModifications"] = pending
	return httpmock.NewJsonResponse(200, map[string]any{"message": "resized", "instanceId": id})
}

// settle applies the pending resize to the live values.
func (f *appDbFake) settle() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.active["pendingModifications"].(map[string]any); ok {
		for k, v := range p {
			f.active[k] = v
		}
	}
	delete(f.active, "pendingModifications")
}

func (f *appDbFake) promote(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active["instanceId"] = id
}

func (f *appDbFake) patchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.patches)
}

func (f *appDbFake) lastPatch(t *testing.T) patchCall {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.patches) == 0 {
		t.Fatal("no PATCH was sent")
	}
	return f.patches[len(f.patches)-1]
}

func appDbConfig(org, body string) string {
	return fmt.Sprintf(`
provider "quant" {
  organization = %[1]q
  bearer       = "testtoken"
}

resource "quant_application_database" "test" {
  application = "api"
  %[2]s
}
`, org, body)
}

func checkPatches(f *appDbFake, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := f.patchCount(); got != want {
			return fmt.Errorf("PATCH calls: got %d, want %d", got, want)
		}
		return nil
	}
}

func checkLastPatch(t *testing.T, f *appDbFake, wantID string, want map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got := f.lastPatch(t)
		if got.instanceID != wantID {
			return fmt.Errorf("PATCH instance: got %s, want %s", got.instanceID, wantID)
		}
		if fmt.Sprint(got.body) != fmt.Sprint(want) {
			return fmt.Errorf("PATCH body: got %v, want %v", got.body, want)
		}
		return nil
	}
}

func TestApplicationDatabase_AdoptImportResizeDestroy(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Adopt: the size matches, so nothing is sent.
				Config: appDbConfig("acme", `instance_class = "db.t4g.micro"`),
				Check: resource.ComposeTestCheckFunc(
					checkPatches(f, 0),
					resource.TestCheckResourceAttr(appDbRes, "organisation", "acme"),
					resource.TestCheckResourceAttr(appDbRes, "instance_id", "acme-api-db"),
					resource.TestCheckResourceAttr(appDbRes, "storage_gb", "20"),
					resource.TestCheckResourceAttr(appDbRes, "multi_az", "false"),
					resource.TestCheckResourceAttr(appDbRes, "apply_immediately", "true"),
				),
			},
			{
				ResourceName:      appDbRes,
				ImportState:       true,
				ImportStateId:     "acme/api",
				ImportStateVerify: true, ImportStateVerifyIdentifierAttribute: "application",
			},
			{
				// Only the changed fields go in the body. The pending resize is
				// laid over the live values, so the plan after apply is empty.
				Config: appDbConfig("acme", `
  instance_class = "db.t4g.small"
  storage_gb     = 30`),
				Check: resource.ComposeTestCheckFunc(
					checkPatches(f, 1),
					checkLastPatch(t, f, "acme-api-db", map[string]any{"applyImmediately": true, "instanceClass": "db.t4g.small", "storageGb": float64(30)}),
					resource.TestCheckResourceAttr(appDbRes, "instance_class", "db.t4g.small"),
					resource.TestCheckResourceAttr(appDbRes, "storage_gb", "30"),
				),
			},
			{
				PreConfig: f.settle,
				Config: appDbConfig("acme", `
  instance_class = "db.t4g.small"
  storage_gb     = 30`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            checkPatches(f, 1),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if f.deletes != 0 {
				return fmt.Errorf("destroy sent %d DELETE calls", f.deletes)
			}
			return nil
		},
	})
}

func TestApplicationDatabase_MaintenanceWindowKeepsAnEmptyPlan(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")
	cfg := appDbConfig("acme", `
  multi_az          = true
  apply_immediately = false`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					checkLastPatch(t, f, "acme-api-db", map[string]any{"applyImmediately": false, "multiAz": true}),
					resource.TestCheckResourceAttr(appDbRes, "multi_az", "true"),
				),
			},
			{
				// RDS still reports multiAz false live; the pending value counts.
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            checkPatches(f, 1),
			},
		},
	})
}

func TestApplicationDatabase_PromoteOutsideTerraformFollowsTheActiveInstance(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appDbConfig("acme", `storage_gb = 20`)},
			{
				PreConfig: func() { f.promote("acme-api-db-postgres") },
				Config:    appDbConfig("acme", `storage_gb = 40`),
				Check: resource.ComposeTestCheckFunc(
					checkLastPatch(t, f, "acme-api-db-postgres", map[string]any{"applyImmediately": true, "storageGb": float64(40)}),
					resource.TestCheckResourceAttr(appDbRes, "instance_id", "acme-api-db-postgres"),
				),
			},
		},
	})
}

func TestApplicationDatabase_StorageChangesThePlatformRefusesFailThePlan(t *testing.T) {
	mockAppDbServer(t, "acme", "api")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appDbConfig("acme", `storage_gb = 20`)},
			{
				Config:      appDbConfig("acme", `storage_gb = 21`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`at least 22 GB from 20 GB`),
			},
			{
				Config:             appDbConfig("acme", `storage_gb = 22`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestApplicationDatabase_StorageCannotShrink(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")
	f.active["storageGb"] = 50

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appDbConfig("acme", ``)},
			{
				Config:      appDbConfig("acme", `storage_gb = 40`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Storage cannot shrink: it is 50 GB`),
			},
		},
	})
}

func TestApplicationDatabase_NoDatabaseFailsCreate(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")
	f.active = nil

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appDbConfig("acme", `storage_gb = 20`),
				ExpectError: regexp.MustCompile(`has no active database`),
			},
		},
	})
}

func TestApplicationDatabase_409ShowsThePlatformMessage(t *testing.T) {
	f := mockAppDbServer(t, "acme", "api")
	f.patchStatus = 409
	f.patchBody = map[string]any{"message": "Database acme-api-db is already being changed. Wait until it is available.", "operation": "promote"}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appDbConfig("acme", `instance_class = "db.t4g.large"`),
				ExpectError: regexp.MustCompile(`already being changed`),
			},
		},
	})
}

func TestApplicationDatabase_ImportIDForms(t *testing.T) {
	mockAppDbServer(t, "acme", "api")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appDbConfig("acme", ``)},
			{ResourceName: appDbRes, ImportState: true, ImportStateId: "api", ImportStateVerify: true, ImportStateVerifyIdentifierAttribute: "application"},
			{ResourceName: appDbRes, ImportState: true, ImportStateId: "a/b/c", ExpectError: regexp.MustCompile(`expected organisation/application`)},
		},
	})
}
