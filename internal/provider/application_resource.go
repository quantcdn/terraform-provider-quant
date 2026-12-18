package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"
	"github.com/quantcdn/terraform-provider-quant/v5/internal/client"
	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_application"
)

var (
	_ resource.Resource                = (*applicationResource)(nil)
	_ resource.ResourceWithConfigure   = (*applicationResource)(nil)
	_ resource.ResourceWithImportState = (*applicationResource)(nil)
)

func NewApplicationResource() resource.Resource {
	return &applicationResource{}
}

type applicationResource struct {
	client *client.Client
}

func (r *applicationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

func (r *applicationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	s := resource_application.ApplicationResourceSchema(ctx)
	removeDatabaseDefaults(&s)
	resp.Schema = s
}

func (r *applicationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected resource configure type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = c
}

func (r *applicationResource) getOrg(data *resource_application.ApplicationModel) string {
	if !data.Organisation.IsNull() && !data.Organisation.IsUnknown() {
		return data.Organisation.ValueString()
	}
	return r.client.Organization
}

func (r *applicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data resource_application.ApplicationModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(callApplicationCreateAPI(ctx, r, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read back the created application to populate computed fields
	resp.Diagnostics.Append(callApplicationReadAPI(ctx, r, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *applicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data resource_application.ApplicationModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(callApplicationReadAPI(ctx, r, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *applicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// The V3 Applications API does not have an Update endpoint.
	// If only computed fields changed (drift in server-computed values),
	// refresh state from the API instead of erroring. Metadata has its own
	// endpoint and is replaced as a whole.
	var data resource_application.ApplicationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(putApplicationMetadata(ctx, r, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(callApplicationReadAPI(ctx, r, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *applicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data resource_application.ApplicationModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(callApplicationDeleteAPI(ctx, r, &data)...)
}

func (r *applicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import ID format: "app_name" (organization comes from provider config)
	resource.ImportStatePassthroughID(ctx, path.Root("app_name"), req, resp)
}

// buildCreateApplicationRequest constructs the SDK CreateApplicationRequest from the Terraform model.
func buildCreateApplicationRequest(ctx context.Context, data *resource_application.ApplicationModel) (*quantadmingo.CreateApplicationRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	// ComposeDefinition — build the SDK Compose struct field-by-field from
	// the typed Terraform value to avoid json.Marshal on Terraform internal types.
	var compose quantadmingo.Compose
	if !data.ComposeDefinition.IsNull() && !data.ComposeDefinition.IsUnknown() {
		cd := data.ComposeDefinition
		cf := composeFields{
			Architecture:             cd.Architecture,
			Containers:               cd.Containers,
			EnableCrossAppNetworking: cd.EnableCrossAppNetworking,
			EnableCrossEnvNetworking: cd.EnableCrossEnvNetworking,
			MaxCapacity:              cd.MaxCapacity,
			MinCapacity:              cd.MinCapacity,
			SpotConfiguration:        cd.SpotConfiguration,
			TaskCpu:                  cd.TaskCpu,
			TaskMemory:               cd.TaskMemory,
		}
		var d diag.Diagnostics
		compose, d = buildSDKCompose(ctx, cf)
		diags.Append(d...)
		if diags.HasError() {
			return nil, diags
		}
	}

	sdkReq := quantadmingo.NewCreateApplicationRequest(data.AppName.ValueString(), compose)

	// Set optional fields
	if !data.MinCapacity.IsNull() && !data.MinCapacity.IsUnknown() {
		sdkReq.SetMinCapacity(int32(data.MinCapacity.ValueInt64()))
	}
	if !data.MaxCapacity.IsNull() && !data.MaxCapacity.IsUnknown() {
		sdkReq.SetMaxCapacity(int32(data.MaxCapacity.ValueInt64()))
	}

	// Database configuration — now a nested DatabaseValue object.
	if db, ok := createDatabaseRequest(data.Database); ok {
		sdkReq.SetDatabase(db)
	}

	// Filesystem configuration — now a nested FilesystemValue object.
	if !data.Filesystem.IsNull() && !data.Filesystem.IsUnknown() {
		fs := quantadmingo.NewCreateApplicationRequestFilesystem()
		hasFilesystem := false

		if !data.Filesystem.Required.IsNull() && !data.Filesystem.Required.IsUnknown() {
			fs.SetRequired(data.Filesystem.Required.ValueBool())
			hasFilesystem = true
		}
		if !data.Filesystem.MountPath.IsNull() && !data.Filesystem.MountPath.IsUnknown() {
			fs.SetMountPath(data.Filesystem.MountPath.ValueString())
			hasFilesystem = true
		}

		if hasFilesystem {
			sdkReq.SetFilesystem(*fs)
		}
	}

	// Environment variables — now a types.List of nested EnvironmentValue objects.
	if !data.Environment.IsNull() && !data.Environment.IsUnknown() {
		var envValues []resource_application.EnvironmentValue
		diags.Append(data.Environment.ElementsAs(ctx, &envValues, false)...)
		if diags.HasError() {
			return nil, diags
		}
		var envVars []quantadmingo.CreateApplicationRequestEnvironmentInner
		for _, ev := range envValues {
			item := quantadmingo.NewCreateApplicationRequestEnvironmentInner()
			if !ev.Name.IsNull() && !ev.Name.IsUnknown() {
				v := ev.Name.ValueString()
				item.Name = &v
			}
			if !ev.Value.IsNull() && !ev.Value.IsUnknown() {
				v := ev.Value.ValueString()
				item.Value = &v
			}
			envVars = append(envVars, *item)
		}
		if len(envVars) > 0 {
			sdkReq.SetEnvironment(envVars)
		}
	}

	md, mdDiags := applicationMetadataFromPlan(ctx, data.Metadata)
	diags.Append(mdDiags...)
	if md != nil {
		sdkReq.SetMetadata(md)
	}

	return sdkReq, diags
}

// callApplicationCreateAPI creates a new application via the V3 API.
func callApplicationCreateAPI(ctx context.Context, r *applicationResource, data *resource_application.ApplicationModel) (diags diag.Diagnostics) {
	if data.AppName.IsNull() || data.AppName.IsUnknown() {
		diags.AddAttributeError(
			path.Root("app_name"),
			"Missing app_name attribute",
			"Cannot create an application without an app_name.",
		)
		return
	}

	sdkReq, buildDiags := buildCreateApplicationRequest(ctx, data)
	diags.Append(buildDiags...)
	if diags.HasError() {
		return
	}

	org := r.getOrg(data)

	app, resp, err := r.client.Instance.ApplicationsAPI.CreateApplication(r.client.AuthContext, org).CreateApplicationRequest(*sdkReq).Execute()

	if err != nil {
		if resp != nil {
			switch resp.StatusCode {
			case http.StatusUnauthorized:
				diags.AddError(
					"Authentication Failed",
					"Failed to authenticate with the Quant API. Please check your API token is valid.",
				)
				return
			case http.StatusForbidden:
				apiMsg := extractAPIErrorMessage(resp, err)
				diags.AddError("Authorization Failed", apiMsg)
				return
			case http.StatusBadRequest:
				apiMsg := extractAPIErrorMessage(resp, err)
				diags.AddError("Invalid Application Configuration", apiMsg)
				return
			case http.StatusConflict:
				apiMsg := extractAPIErrorMessage(resp, err)
				diags.AddError("Application Already Exists", apiMsg)
				return
			}
		}
		diags.AddError(
			"Unable to Create Application",
			fmt.Sprintf("An unexpected error occurred: %s", err.Error()),
		)
		return
	}

	// Store the app name from the response (should match what was sent)
	data.AppName = types.StringValue(app.GetAppName())

	// Application creation is asynchronous — poll until it becomes available.
	createStateConf := retry.StateChangeConf{
		Pending: []string{"CREATING", "not_found"},
		Target:  []string{"ACTIVE"},
		Refresh: func() (interface{}, string, error) {
			appResult, resp, err := r.client.Instance.ApplicationsAPI.GetApplication(r.client.AuthContext, org, data.AppName.ValueString()).Execute()
			if err != nil {
				if resp != nil && resp.StatusCode == http.StatusNotFound {
					return nil, "not_found", nil
				}
				statusCode := 0
				if resp != nil {
					statusCode = resp.StatusCode
				}
				return nil, "", fmt.Errorf("error checking application status (HTTP %d): %v", statusCode, err)
			}

			status := "ACTIVE"
			if appResult.HasStatus() {
				status = appResult.GetStatus()
			}

			if status == "FAILED" {
				return appResult, status, fmt.Errorf("application creation failed")
			}

			return appResult, status, nil
		},
		Timeout:      15 * time.Minute,
		Delay:        10 * time.Second,
		MinTimeout:   5 * time.Second,
		PollInterval: 15 * time.Second,
	}

	_, err = createStateConf.WaitForStateContext(ctx)
	if err != nil {
		diags.AddError(
			"Application creation timeout",
			fmt.Sprintf("Application was created but did not become ready within the timeout period. This may indicate the application is still being provisioned. Error: %s", err.Error()),
		)
	}

	return
}

// callApplicationReadAPI reads an application from the V3 API and updates the model.
func callApplicationReadAPI(ctx context.Context, r *applicationResource, data *resource_application.ApplicationModel) (diags diag.Diagnostics) {
	if data.AppName.IsNull() || data.AppName.IsUnknown() {
		diags.AddError(
			"Unable to read application",
			"The application app_name is unknown.",
		)
		return
	}

	org := r.getOrg(data)
	app, resp, err := r.client.Instance.ApplicationsAPI.GetApplication(r.client.AuthContext, org, data.AppName.ValueString()).Execute()
	if err != nil {
		diags.Append(applicationReadError(resp, err, data.AppName.ValueString(), org)...)
		return
	}

	diags.Append(setApplicationState(ctx, app, data)...)
	return
}

// applicationReadError turns a failed GetApplication call into a diagnostic.
func applicationReadError(resp *http.Response, err error, appName, org string) (diags diag.Diagnostics) {
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		diags.AddError(
			"Application Not Found",
			fmt.Sprintf("Application '%s' was not found in organization '%s'.", appName, org),
		)
		return
	}
	errMsg := err.Error()
	if resp != nil && resp.Body != nil {
		if body, readErr := io.ReadAll(resp.Body); readErr == nil && len(body) > 0 {
			errMsg = string(body)
		}
	}
	diags.AddError("Unable to read application", fmt.Sprintf("Error: %s", errMsg))
	return
}

// setApplicationState writes an API Application into the model. Every
// Computed attribute MUST be set on every read, or it stays unknown after
// apply and the Pulumi bridge panics with
// "rawStateDeltaHelper cannot process unknown PropertyValue values".
func setApplicationState(ctx context.Context, app *quantadmingo.Application, data *resource_application.ApplicationModel) diag.Diagnostics {
	setApplicationScalars(app, data)
	diags := setApplicationStringLists(ctx, app, data)
	diags.Append(setApplicationObjects(ctx, app, data)...)
	diags.Append(setApplicationObjectLists(ctx, app, data)...)

	// The Application GET response does not return environment variables or
	// a self-link. Keep the current state if known; otherwise null.
	if data.Environment.IsUnknown() {
		data.Environment = types.ListNull(resource_application.EnvironmentValue{}.Type(ctx))
	}
	if data.Application.IsUnknown() {
		data.Application = types.StringNull()
	}

	diags.Append(setApplicationMetadataState(ctx, app, data)...)
	return diags
}

func setApplicationScalars(app *quantadmingo.Application, data *resource_application.ApplicationModel) {
	data.AppName = types.StringValue(app.GetAppName())
	data.Organisation = types.StringValue(app.GetOrganisation())
	data.Status = types.StringPointerValue(ptrStr(app.GetStatusOk()))
	data.DeploymentStatus = types.StringPointerValue(ptrStr(app.GetDeploymentStatusOk()))
	data.CreationStatus = types.StringPointerValue(ptrStr(app.GetCreationStatusOk()))
	data.CurrentStep = types.StringPointerValue(ptrStr(app.GetCurrentStepOk()))
	data.ErrorMessage = types.StringPointerValue(ptrStr(app.GetErrorMessageOk()))
	data.DatabaseEndpoint = types.StringPointerValue(ptrStr(app.GetDatabaseEndpointOk()))
	data.FilesystemId = types.StringPointerValue(ptrStr(app.GetFilesystemIdOk()))
	data.RunningCount = types.Int64PointerValue(ptrInt32AsInt64(app.GetRunningCountOk()))
	data.DesiredCount = types.Int64PointerValue(ptrInt32AsInt64(app.GetDesiredCountOk()))
	// Deprecated in the API: not returned here, so keptCapacity keeps the
	// configured value. Read in case an older API still sends it.
	data.MinCapacity = keptCapacity(app.MinCapacity.Get(), data.MinCapacity) //nolint:staticcheck // see above
	data.MaxCapacity = keptCapacity(app.MaxCapacity.Get(), data.MaxCapacity) //nolint:staticcheck // see above
}

func setApplicationStringLists(ctx context.Context, app *quantadmingo.Application, data *resource_application.ApplicationModel) diag.Diagnostics {
	var diags diag.Diagnostics
	var d diag.Diagnostics
	data.ContainerNames, d = stringListOrNull(ctx, app.ContainerNames)
	diags.Append(d...)
	// Deprecated in the API and in the schema; null unless an older API sends it.
	data.EnvironmentNames, d = stringListOrNull(ctx, app.EnvironmentNames) //nolint:staticcheck // see above
	diags.Append(d...)
	data.CompletedSteps, d = stringListOrNull(ctx, app.CompletedSteps)
	diags.Append(d...)
	return diags
}

// stringListOrNull is the list for state: null when the API omits it.
func stringListOrNull(ctx context.Context, items []string) (types.List, diag.Diagnostics) {
	if items == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, items)
}

// setApplicationObjects sets the nested objects. get-app-details returns
// neither composeDefinition nor database (create inputs), so Read keeps the
// configured value for those two (application_kept_fields.go).
func setApplicationObjects(ctx context.Context, app *quantadmingo.Application, data *resource_application.ApplicationModel) diag.Diagnostics {
	var diags diag.Diagnostics
	cd, ok := app.GetComposeDefinitionOk()
	diags.Append(setNestedValue(ctx, cd, ok, buildAppComposeDefinitionValue, keptComposeDefinition(ctx, data.ComposeDefinition), &data.ComposeDefinition)...)
	db, ok := app.GetDatabaseOk()
	diags.Append(setNestedValue(ctx, db, ok, buildAppDatabaseValue, keptDatabase(ctx, data.Database), &data.Database)...)
	fs, ok := app.GetFilesystemOk()
	diags.Append(setNestedValue(ctx, fs, ok, buildAppFilesystemValue, resource_application.NewFilesystemValueNull(), &data.Filesystem)...)
	cache, ok := app.GetCacheOk()
	diags.Append(setNestedValue(ctx, cache, ok, buildAppCacheValue, resource_application.NewCacheValueNull(), &data.Cache)...)
	ir, ok := app.GetImageReferenceOk()
	diags.Append(setNestedValue(ctx, ir, ok, buildAppImageReferenceValue, resource_application.NewImageReferenceValueNull(), &data.ImageReference)...)
	sc, ok := app.GetSpotConfigurationOk()
	diags.Append(setNestedValue(ctx, sc, ok, buildAppSpotConfigurationValue, resource_application.NewSpotConfigurationValueNull(), &data.SpotConfiguration)...)
	return diags
}

// setNestedValue sets dst from an optional API object: the built value, or
// absent when the API omits the object. On a build error dst does not change.
func setNestedValue[S any, V any](ctx context.Context, src *S, ok bool, build func(context.Context, *S) (V, diag.Diagnostics), absent V, dst *V) diag.Diagnostics {
	if !ok || src == nil {
		*dst = absent
		return nil
	}
	v, diags := build(ctx, src)
	if !diags.HasError() {
		*dst = v
	}
	return diags
}

func setApplicationObjectLists(ctx context.Context, app *quantadmingo.Application, data *resource_application.ApplicationModel) diag.Diagnostics {
	var diags diag.Diagnostics
	deps, d := buildAppDeploymentInformationList(ctx, app.DeploymentInformation)
	diags.Append(d...)
	if !d.HasError() {
		data.DeploymentInformation = deps
	}
	envs, d := buildAppEnvironmentsList(ctx, app.Environments)
	diags.Append(d...)
	if !d.HasError() {
		data.Environments = envs
	}
	return diags
}

// nullifyUnknownAttrValue is kept for potential future use.
//
//nolint:unused
func nullifyUnknownAttrValue(ctx context.Context, v attr.Value) attr.Value {
	if v.IsUnknown() {
		// Replace with null of the same type.
		switch tv := v.(type) {
		case basetypes.StringValue:
			return types.StringNull()
		case basetypes.Int64Value:
			return types.Int64Null()
		case basetypes.BoolValue:
			return types.BoolNull()
		case basetypes.Float64Value:
			return types.Float64Null()
		case basetypes.ObjectValue:
			return types.ObjectNull(tv.AttributeTypes(ctx))
		case basetypes.ListValue:
			return types.ListNull(tv.ElementType(ctx))
		default:
			// For custom types implementing ObjectValuable, try to get attr types.
			if ov, ok := v.(basetypes.ObjectValuable); ok {
				objVal, diags := ov.ToObjectValue(ctx)
				if !diags.HasError() {
					return types.ObjectNull(objVal.AttributeTypes(ctx))
				}
			}
			return v
		}
	}

	// Not unknown — recurse into objects and lists to resolve nested unknowns.
	switch tv := v.(type) {
	case basetypes.ObjectValue:
		attrs := tv.Attributes()
		resolved := make(map[string]attr.Value, len(attrs))
		for k, child := range attrs {
			resolved[k] = nullifyUnknownAttrValue(ctx, child)
		}
		obj, _ := types.ObjectValue(tv.AttributeTypes(ctx), resolved)
		return obj
	case basetypes.ListValue:
		elems := tv.Elements()
		if len(elems) == 0 {
			return v
		}
		resolved := make([]attr.Value, len(elems))
		for i, elem := range elems {
			// Custom types (ContainersValue, etc.) implement ObjectValuable
			// but aren't basetypes.ObjectValue. Convert first, then recurse.
			if _, isObj := elem.(basetypes.ObjectValue); !isObj {
				if ov, ok := elem.(basetypes.ObjectValuable); ok {
					objVal, d := ov.ToObjectValue(ctx)
					if !d.HasError() {
						resolved[i] = nullifyUnknownAttrValue(ctx, objVal)
						continue
					}
				}
			}
			resolved[i] = nullifyUnknownAttrValue(ctx, elem)
		}
		list, _ := types.ListValue(tv.ElementType(ctx), resolved)
		return list
	}

	return v
}

// callApplicationDeleteAPI deletes an application via the V3 API.
func callApplicationDeleteAPI(ctx context.Context, r *applicationResource, data *resource_application.ApplicationModel) (diags diag.Diagnostics) {
	if data.AppName.IsNull() || data.AppName.IsUnknown() {
		diags.AddAttributeError(
			path.Root("app_name"),
			"Missing app_name attribute",
			"To delete an application the app_name must be known.",
		)
		return
	}

	org := r.getOrg(data)

	resp, err := r.client.Instance.ApplicationsAPI.DeleteApplication(r.client.AuthContext, org, data.AppName.ValueString()).Execute()

	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			// Already deleted — not an error
			return
		}
		if resp != nil && resp.StatusCode == http.StatusBadRequest {
			diags.AddError("Unable to delete application", extractAPIErrorMessage(resp, err))
			return
		}
		diags.AddError(
			"Unable to delete application",
			fmt.Sprintf("Error: %s", err.Error()),
		)
		return
	}

	return
}
