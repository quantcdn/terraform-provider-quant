package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"
)

// environmentDatabaseNote is added to the database description: the API takes
// database only on create and never returns it.
const environmentDatabaseNote = " Used only when the environment is created: a later change is stored in the state and does nothing."

// optionalEnvironmentDatabase makes database, copy_from and mtk_config
// Optional only. They are create inputs that the API does not return, so the
// state keeps the configured value, and an omitted value stays null.
func optionalEnvironmentDatabase(attrs map[string]schema.Attribute) {
	db, ok := attrs["database"].(schema.SingleNestedAttribute)
	if !ok {
		return
	}
	copyFrom, ok := db.Attributes["copy_from"].(schema.SingleNestedAttribute)
	if !ok {
		return
	}
	if mtk, ok := copyFrom.Attributes["mtk_config"].(schema.StringAttribute); ok {
		mtk.Computed = false
		copyFrom.Attributes["mtk_config"] = mtk
	}
	copyFrom.Computed = false
	db.Attributes["copy_from"] = copyFrom
	db.Computed = false
	db.Description += environmentDatabaseNote
	db.MarkdownDescription += environmentDatabaseNote
	attrs["database"] = db
}

// environmentDatabaseRequest is the create body's database, or nil when the
// configuration sets no copy_from.
func environmentDatabaseRequest(ctx context.Context, db basetypes.ObjectValuable, copyFrom basetypes.ObjectValue) (*quantadmingo.CreateEnvironmentRequestDatabase, diag.Diagnostics) {
	var diags diag.Diagnostics
	obj, d := db.ToObjectValue(ctx)
	diags.Append(d...)
	if diags.HasError() || obj.IsNull() || obj.IsUnknown() || copyFrom.IsNull() || copyFrom.IsUnknown() {
		return nil, diags
	}
	var cf struct {
		SourceEnvironment basetypes.StringValue `tfsdk:"source_environment"`
		MtkConfig         basetypes.StringValue `tfsdk:"mtk_config"`
	}
	diags.Append(copyFrom.As(ctx, &cf, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}
	req := quantadmingo.NewCreateEnvironmentRequestDatabaseCopyFrom(cf.SourceEnvironment.ValueString())
	if isKnown(cf.MtkConfig) {
		req.SetMtkConfig(cf.MtkConfig.ValueString())
	}
	out := quantadmingo.NewCreateEnvironmentRequestDatabase()
	out.SetCopyFrom(*req)
	return out, diags
}
