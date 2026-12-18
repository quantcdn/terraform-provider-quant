package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"
	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_application"
)

// The keys a live single read returns (API 4.41.1).
const appSingleReadJSON = `{
  "appName": "web",
  "organisation": "acme",
  "status": "ACTIVE",
  "desiredCount": 2,
  "runningCount": 2,
  "deploymentStatus": "COMPLETED",
  "databaseEndpoint": "web.cluster.example.internal",
  "filesystemId": "fs-0123",
  "containerNames": ["web"],
  "spotConfiguration": {"strategy": "off"},
  "imageReference": {"type": "internal", "identifier": "latest"},
  "metadataAvailable": true,
  "metadata": {"team": "web"},
  "deploymentInformation": [{
    "status": "PRIMARY",
    "createdAt": "2026-12-18T01:02:03Z",
    "updatedAt": "2026-12-18T01:05:00Z",
    "rolloutState": "COMPLETED",
    "rolloutStateReason": "ECS deployment completed.",
    "desiredCount": 2,
    "pendingCount": 0,
    "runningCount": 2,
    "failedTasks": 0
  }]
}`

// The shape of one item of the list route.
const appListItemJSON = `{
  "appName": "web",
  "organisation": "acme",
  "environments": [
    {"envName": "production", "status": "ACTIVE", "deploymentStatus": "COMPLETED", "desiredCount": 2, "runningCount": 2},
    {"envName": "pr-12", "status": "CREATING", "creationStatus": "IN_PROGRESS", "currentStep": "database", "errorMessage": null}
  ]
}`

func unknownApplicationModel() resource_application.ApplicationModel {
	return resource_application.ApplicationModel{
		Status:                types.StringUnknown(),
		DeploymentStatus:      types.StringUnknown(),
		CreationStatus:        types.StringUnknown(),
		CurrentStep:           types.StringUnknown(),
		ErrorMessage:          types.StringUnknown(),
		DatabaseEndpoint:      types.StringUnknown(),
		FilesystemId:          types.StringUnknown(),
		RunningCount:          types.Int64Unknown(),
		DesiredCount:          types.Int64Unknown(),
		MinCapacity:           types.Int64Unknown(),
		MaxCapacity:           types.Int64Unknown(),
		ContainerNames:        types.ListUnknown(types.StringType),
		EnvironmentNames:      types.ListUnknown(types.StringType),
		CompletedSteps:        types.ListUnknown(types.StringType),
		DeploymentInformation: types.ListUnknown(resource_application.DeploymentInformationValue{}.Type(context.Background())),
		Environments:          types.ListUnknown(resource_application.EnvironmentsValue{}.Type(context.Background())),
		Environment:           types.ListUnknown(resource_application.EnvironmentValue{}.Type(context.Background())),
		Application:           types.StringUnknown(),
		Metadata:              types.MapUnknown(types.StringType),
		MetadataAvailable:     types.BoolUnknown(),
		Cache:                 resource_application.NewCacheValueUnknown(),
		ComposeDefinition:     resource_application.NewComposeDefinitionValueUnknown(),
		Database:              resource_application.NewDatabaseValueUnknown(),
		Filesystem:            resource_application.NewFilesystemValueUnknown(),
		ImageReference:        resource_application.NewImageReferenceValueUnknown(),
		SpotConfiguration:     resource_application.NewSpotConfigurationValueUnknown(),
	}
}

func readApplicationJSON(t *testing.T, raw string) resource_application.ApplicationModel {
	t.Helper()
	var app quantadmingo.Application
	if err := json.Unmarshal([]byte(raw), &app); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	data := unknownApplicationModel()
	if diags := setApplicationState(context.Background(), &app, &data); diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	return data
}

// assertNoUnknown fails for each model attribute that is still unknown: an
// unknown Computed value after apply fails Terraform and panics the Pulumi bridge.
func assertNoUnknown(t *testing.T, data resource_application.ApplicationModel) {
	t.Helper()
	v := reflect.ValueOf(data)
	for i := 0; i < v.NumField(); i++ {
		if av, ok := v.Field(i).Interface().(attr.Value); ok && av.IsUnknown() {
			t.Errorf("%s is unknown after read", v.Type().Field(i).Name)
		}
	}
}

func TestSetApplicationState_SingleRead(t *testing.T) {
	data := readApplicationJSON(t, appSingleReadJSON)
	assertNoUnknown(t, data)

	checks := map[string][2]string{
		"deployment_status": {data.DeploymentStatus.ValueString(), "COMPLETED"},
		"database_endpoint": {data.DatabaseEndpoint.ValueString(), "web.cluster.example.internal"},
		"filesystem_id":     {data.FilesystemId.ValueString(), "fs-0123"},
		"spot strategy":     {data.SpotConfiguration.Strategy.ValueString(), "off"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	assertNullOnSingleRead(t, data)
	assertDeploymentItem(t, data)
}

func assertNullOnSingleRead(t *testing.T, data resource_application.ApplicationModel) {
	t.Helper()
	nulls := map[string]attr.Value{
		"environments":      data.Environments,
		"environment_names": data.EnvironmentNames,
		"completed_steps":   data.CompletedSteps,
		"min_capacity":      data.MinCapacity,
		"database":          data.Database,
	}
	for name, v := range nulls {
		if !v.IsNull() {
			t.Errorf("%s = %v, want null on a single read", name, v)
		}
	}
}

func assertDeploymentItem(t *testing.T, data resource_application.ApplicationModel) {
	t.Helper()
	var deps []resource_application.DeploymentInformationValue
	data.DeploymentInformation.ElementsAs(context.Background(), &deps, false)
	if len(deps) != 1 {
		t.Fatalf("deployment_information has %d items, want 1", len(deps))
	}
	d := deps[0]
	want := map[string][2]attr.Value{
		"rollout_state": {d.RolloutState, types.StringValue("COMPLETED")},
		"running_count": {d.RunningCount, types.Int64Value(2)},
		"failed_tasks":  {d.FailedTasks, types.Int64Value(0)},
		"updated_at":    {d.UpdatedAt, types.StringValue("2026-12-18T01:05:00Z")},
		"deployment_id": {d.DeploymentId, types.StringNull()},
		"image_tag":     {d.ImageTag, types.StringNull()},
	}
	for name, c := range want {
		if !c[0].Equal(c[1]) {
			t.Errorf("deployment_information[0].%s = %v, want %v", name, c[0], c[1])
		}
	}
}

func TestSetApplicationState_ListItem(t *testing.T) {
	data := readApplicationJSON(t, appListItemJSON)
	assertNoUnknown(t, data)

	var envs []resource_application.EnvironmentsValue
	data.Environments.ElementsAs(context.Background(), &envs, false)
	if len(envs) != 2 {
		t.Fatalf("environments has %d items, want 2", len(envs))
	}
	if envs[0].EnvName.ValueString() != "production" || envs[0].DesiredCount.ValueInt64() != 2 {
		t.Errorf("environments[0] = %+v", envs[0])
	}
	if envs[1].CurrentStep.ValueString() != "database" || !envs[1].ErrorMessage.IsNull() || !envs[1].RunningCount.IsNull() {
		t.Errorf("environments[1] = %+v", envs[1])
	}
	if !data.SpotConfiguration.IsNull() || !data.DeploymentInformation.IsNull() {
		t.Errorf("objects the list route omits must be null")
	}
}

func TestSetApplicationState_Creating(t *testing.T) {
	data := readApplicationJSON(t, `{"appName":"web","organisation":"acme","status":"CREATING","creationStatus":"IN_PROGRESS","currentStep":"service","completedSteps":["database","filesystem"]}`)
	assertNoUnknown(t, data)

	var steps []string
	data.CompletedSteps.ElementsAs(context.Background(), &steps, false)
	if data.CreationStatus.ValueString() != "IN_PROGRESS" || data.CurrentStep.ValueString() != "service" || len(steps) != 2 {
		t.Errorf("creation fields = %v %v %v", data.CreationStatus, data.CurrentStep, steps)
	}
}
