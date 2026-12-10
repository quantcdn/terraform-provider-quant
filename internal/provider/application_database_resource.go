package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"

	"github.com/quantcdn/terraform-provider-quant/v5/internal/client"
	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_application_database"
)

var (
	_ resource.Resource                = (*applicationDatabaseResource)(nil)
	_ resource.ResourceWithConfigure   = (*applicationDatabaseResource)(nil)
	_ resource.ResourceWithImportState = (*applicationDatabaseResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*applicationDatabaseResource)(nil)
)

type applicationDatabaseModel = resource_application_database.ApplicationDatabaseModel

// databaseSize is the size of a database as Terraform sees it: the live
// values with any resize RDS has accepted but not applied laid over them.
type databaseSize struct {
	InstanceID    string
	InstanceClass string
	StorageGb     int64
	MultiAz       bool
	// Serverless is true for an Aurora Serverless cluster. It has the ACU
	// fields and none of the RDS instance fields.
	Serverless            bool
	MinAcu                float64
	MaxAcu                float64
	SecondsUntilAutoPause int64
}

const auroraServerlessClass = "aurora-serverless"

func NewApplicationDatabaseResource() resource.Resource {
	return &applicationDatabaseResource{}
}

type applicationDatabaseResource struct {
	client *client.Client
}

func (r *applicationDatabaseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application_database"
}

// applicationDatabaseDescriptions replace the generated descriptions. Pulumi
// takes its SDK docs from these.
var applicationDatabaseDescriptions = map[string]string{
	"organisation":             "The organisation machine name. Defaults to the provider organisation. A change replaces the resource.",
	"application":              "The application name. A change replaces the resource.",
	"instance_id":              "The active database instance. It changes when a new database is promoted.",
	"instance_class":           "RDS instance only. The instance class. If not set, the current class is kept.",
	"storage_gb":               "RDS instance only. Allocated storage in GiB, 20 to 900. It grows only, by at least 10 %. Storage autoscaling is on, up to 1000. If not set, the current allocation is kept.",
	"multi_az":                 "RDS instance only. Whether the database has a standby in a second availability zone. If not set, the current value is kept.",
	"min_acu":                  "Aurora Serverless only. The capacity floor in ACUs, 0 to 16 in steps of 0.5. 0 lets the cluster pause when idle. If not set, the current value is kept.",
	"max_acu":                  "Aurora Serverless only. The capacity ceiling in ACUs, 1 to 16 in steps of 0.5. If not set, the current value is kept.",
	"seconds_until_auto_pause": "Aurora Serverless only. The idle time in seconds, 300 to 86400, before a cluster with min_acu 0 pauses. If not set, the current value is kept.",
	"apply_immediately":        "true (default): resize now. false: resize in the next maintenance window. The value is not stored on the platform. An Aurora Serverless cluster always resizes now.",
}

func (r *applicationDatabaseResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	s := resource_application_database.ApplicationDatabaseResourceSchema(ctx)
	s.Description = "The size of an application's active database. Create adopts the database the application already has; " +
		"destroy removes it from the state only and never deletes the database. Add, promote and delete databases in the dashboard or the API."
	s.MarkdownDescription = s.Description
	if a, ok := s.Attributes["application"].(schema.StringAttribute); ok {
		a.Required, a.Optional, a.Computed = true, false, false
		s.Attributes["application"] = a
	}
	addUseStateForUnknown(s.Attributes)
	addRequiresReplace(s.Attributes, "organisation", "application")
	for name, text := range applicationDatabaseDescriptions {
		s.Attributes[name] = withDescription(s.Attributes[name], text)
	}
	resp.Schema = s
}

func (r *applicationDatabaseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected resource configure type", fmt.Sprintf("Expected *client.Client, got: %T.", req.ProviderData))
		return
	}
	r.client = c
}

func (r *applicationDatabaseResource) org(data *applicationDatabaseModel) string {
	return orgOr(data.Organisation, r.client.Organization)
}

// ModifyPlan refuses a storage change that the platform refuses, so that the
// plan fails and not the apply.
func (r *applicationDatabaseResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state applicationDatabaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	stateSize := databaseSize{Serverless: isKnown(state.MaxAcu) && !isKnown(state.StorageGb)}
	for _, name := range wrongClassFields(&plan, stateSize) {
		resp.Diagnostics.AddAttributeError(path.Root(name), "Attribute does not apply", wrongClassText(name, stateSize))
	}
	if !isKnown(plan.StorageGb) || !isKnown(state.StorageGb) {
		return
	}
	if msg := storageChangeError(state.StorageGb.ValueInt64(), plan.StorageGb.ValueInt64()); msg != "" {
		resp.Diagnostics.AddAttributeError(path.Root("storage_gb"), "Invalid storage change", msg)
	}
}

// storageChangeError mirrors the portal rule: storage never shrinks, and a
// growth is at least 10 % (rounded up), as RDS requires.
func storageChangeError(current, planned int64) string {
	if planned == current {
		return ""
	}
	if planned < current {
		return fmt.Sprintf("Storage cannot shrink: it is %d GB.", current)
	}
	if minimum := (current*11 + 9) / 10; planned < minimum {
		return fmt.Sprintf("Storage must grow by at least 10 %%: at least %d GB from %d GB.", minimum, current)
	}
	return ""
}

func (r *applicationDatabaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data applicationDatabaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *applicationDatabaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data applicationDatabaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// apply reads the active database, resizes it when the plan differs, and
// fills data. The state takes the planned size: right after a resize, RDS can
// still report the old values.
func (r *applicationDatabaseResource) apply(ctx context.Context, data *applicationDatabaseModel) diag.Diagnostics {
	var diags diag.Diagnostics
	current, found, d := r.readSize(ctx, data)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if !found {
		diags.AddError("Application has no database",
			fmt.Sprintf("Application %q has no active database. Create the application with a database, or add one in the dashboard.", data.Application.ValueString()))
		return diags
	}
	if wrong := wrongClassFields(data, current); len(wrong) > 0 {
		for _, name := range wrong {
			diags.AddAttributeError(path.Root(name), "Attribute does not apply", wrongClassText(name, current))
		}
		return diags
	}
	if body, changed := resizeBody(data, current); changed {
		diags.Append(r.resize(ctx, data, current.InstanceID, body)...)
		if diags.HasError() {
			return diags
		}
	}
	fillPlanned(data, current, r.org(data))
	return diags
}

// resizeBody builds the PATCH body from the zero value with only the fields
// that are set and differ from the current size.
func resizeBody(data *applicationDatabaseModel, current databaseSize) (quantadmingo.ResizeApplicationDatabaseRequest, bool) {
	if current.Serverless {
		return serverlessResizeBody(data, current)
	}
	body := quantadmingo.ResizeApplicationDatabaseRequest{}
	changed := false
	if isKnown(data.InstanceClass) && data.InstanceClass.ValueString() != current.InstanceClass {
		body.SetInstanceClass(data.InstanceClass.ValueString())
		changed = true
	}
	if isKnown(data.StorageGb) && data.StorageGb.ValueInt64() != current.StorageGb {
		body.SetStorageGb(int32(data.StorageGb.ValueInt64()))
		changed = true
	}
	if isKnown(data.MultiAz) && data.MultiAz.ValueBool() != current.MultiAz {
		body.SetMultiAz(data.MultiAz.ValueBool())
		changed = true
	}
	if changed {
		body.SetApplyImmediately(!isKnown(data.ApplyImmediately) || data.ApplyImmediately.ValueBool())
	}
	return body, changed
}

// fillPlanned keeps the planned values and takes the rest from current.
func fillPlanned(data *applicationDatabaseModel, current databaseSize, org string) {
	data.Organisation = types.StringValue(org)
	data.InstanceId = types.StringValue(current.InstanceID)
	if !isKnown(data.ApplyImmediately) {
		data.ApplyImmediately = types.BoolValue(true)
	}
	if current.Serverless {
		fillPlannedServerless(data, current)
		return
	}
	data.MinAcu, data.MaxAcu, data.SecondsUntilAutoPause = types.NumberNull(), types.NumberNull(), types.Int64Null()
	if !isKnown(data.InstanceClass) {
		data.InstanceClass = types.StringValue(current.InstanceClass)
	}
	if !isKnown(data.StorageGb) {
		data.StorageGb = types.Int64Value(current.StorageGb)
	}
	if !isKnown(data.MultiAz) {
		data.MultiAz = types.BoolValue(current.MultiAz)
	}
}

func (r *applicationDatabaseResource) resize(ctx context.Context, data *applicationDatabaseModel, instanceID string, body quantadmingo.ResizeApplicationDatabaseRequest) diag.Diagnostics {
	var diags diag.Diagnostics
	_, httpResp, err := r.client.Instance.ApplicationDatabaseAPI.
		ResizeApplicationDatabase(r.client.AuthContext, r.org(data), data.Application.ValueString(), instanceID).
		ResizeApplicationDatabaseRequest(body).Execute()
	if err != nil {
		diags.AddError("Unable to resize database "+instanceID, databaseErrorText(httpResp, err))
	}
	return diags
}

func (r *applicationDatabaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data applicationDatabaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, found, diags := r.readSize(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	setSize(&data, current, r.org(&data))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// setSize writes the read size into data. apply_immediately is not stored on
// the platform, so it keeps its value (true after an import).
func setSize(data *applicationDatabaseModel, current databaseSize, org string) {
	data.Organisation = types.StringValue(org)
	data.InstanceId = types.StringValue(current.InstanceID)
	if !isKnown(data.ApplyImmediately) {
		data.ApplyImmediately = types.BoolValue(true)
	}
	if current.Serverless {
		setServerlessSize(data, current)
		return
	}
	data.InstanceClass = types.StringValue(current.InstanceClass)
	data.StorageGb = types.Int64Value(current.StorageGb)
	data.MultiAz = types.BoolValue(current.MultiAz)
	data.MinAcu, data.MaxAcu, data.SecondsUntilAutoPause = types.NumberNull(), types.NumberNull(), types.Int64Null()
}

// Delete removes the resource from the state only. The database stays: an
// application cannot run without one, and deleting it loses the data.
func (r *applicationDatabaseResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Database not deleted",
		"quant_application_database was removed from the state. The database and its size are unchanged.")
}

// ImportState takes "organisation/application", or "application" for the
// provider organisation.
func (r *applicationDatabaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var data applicationDatabaseModel
	org, app, err := splitApplicationDatabaseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	data.Organisation = types.StringValue(org)
	data.Application = types.StringValue(app)
	current, found, diags := r.readSize(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.Diagnostics.AddError("No database to import", fmt.Sprintf("Application %q has no active database.", app))
		return
	}
	setSize(&data, current, r.org(&data))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func splitApplicationDatabaseID(id string) (org, app string, err error) {
	parts := strings.Split(id, "/")
	switch {
	case len(parts) == 1 && parts[0] != "":
		return "", parts[0], nil
	case len(parts) == 2 && parts[0] != "" && parts[1] != "":
		return parts[0], parts[1], nil
	}
	return "", "", fmt.Errorf("expected organisation/application or application, got %q", id)
}

// readSize reads the active database. found is false when the application
// has none or does not exist.
func (r *applicationDatabaseResource) readSize(ctx context.Context, data *applicationDatabaseModel) (databaseSize, bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	out, httpResp, err := r.client.Instance.ApplicationDatabaseAPI.
		GetApplicationDatabases(r.client.AuthContext, r.org(data), data.Application.ValueString()).Execute()
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
			return databaseSize{}, false, diags
		}
		diags.AddError("Unable to read the application database", databaseErrorText(httpResp, err))
		return databaseSize{}, false, diags
	}
	active := out.Active.Get()
	if active == nil {
		return databaseSize{}, false, diags
	}
	return sizeOf(active), true, diags
}

// sizeOf lays the pending resize over the live values, as the dashboard form
// does. Without it, every apply with apply_immediately = false, and every
// apply during a resize, would end in a diff.
func sizeOf(db *quantadmingo.ApplicationDatabaseInstance) databaseSize {
	if db.GetClass() == auroraServerlessClass {
		return serverlessSizeOf(db)
	}
	size := databaseSize{
		InstanceID:    db.GetInstanceId(),
		InstanceClass: db.GetInstanceClass(),
		StorageGb:     int64(db.GetStorageGb()),
		MultiAz:       db.GetMultiAz(),
	}
	pending, ok := db.GetPendingModificationsOk()
	if !ok || pending == nil {
		return size
	}
	if v, ok := pending.GetInstanceClassOk(); ok {
		size.InstanceClass = *v
	}
	if v, ok := pending.GetStorageGbOk(); ok {
		size.StorageGb = int64(*v)
	}
	if v, ok := pending.GetMultiAzOk(); ok {
		size.MultiAz = *v
	}
	return size
}

func databaseErrorText(httpResp *http.Response, err error) string {
	if msg := parseAPIError(httpResp); msg != "" {
		return msg
	}
	return err.Error()
}
