package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"

	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_application"
)

// createDatabaseRequest builds the database of an application create from the
// zero value. The SDK constructor fills spec defaults, and from 4.41 these
// include maxAcu, which an RDS instance does not have. ok is false when the
// block sets nothing.
func createDatabaseRequest(v resource_application.DatabaseValue) (quantadmingo.CreateApplicationRequestDatabase, bool) {
	db := quantadmingo.CreateApplicationRequestDatabase{}
	if v.IsNull() || v.IsUnknown() {
		return db, false
	}
	set := false
	if isKnown(v.Class) {
		db.SetClass(v.Class.ValueString())
		set = true
	}
	if f, ok := numberValue(v.MaxAcu); ok {
		db.SetMaxAcu(float32(f))
		set = true
	}
	if isKnown(v.Engine) {
		db.SetEngine(v.Engine.ValueString())
		set = true
	}
	if isKnown(v.InstanceClass) {
		db.SetInstanceClass(v.InstanceClass.ValueString())
		set = true
	}
	if isKnown(v.StorageGb) {
		db.SetStorageGb(int32(v.StorageGb.ValueInt64()))
		set = true
	}
	if isKnown(v.MultiAz) {
		db.SetMultiAz(v.MultiAz.ValueBool())
		set = true
	}
	return db, set
}

// databaseDefaultedAttrs carry spec defaults in the generated schema. The
// defaults of instance_class, storage_gb and multi_az belong to an RDS
// instance, so with them every aurora-serverless block planned and sent RDS
// sizes; a class default planned a change on every application created
// before class existed. The API applies the same defaults.
var databaseDefaultedAttrs = []string{"class", "instance_class", "storage_gb", "multi_az"}

func removeDatabaseDefaults(s *schema.Schema) {
	db, ok := s.Attributes["database"].(schema.SingleNestedAttribute)
	if !ok {
		return
	}
	for _, name := range databaseDefaultedAttrs {
		switch a := db.Attributes[name].(type) {
		case schema.StringAttribute:
			a.Default = nil
			db.Attributes[name] = a
		case schema.Int64Attribute:
			a.Default = nil
			db.Attributes[name] = a
		case schema.BoolAttribute:
			a.Default = nil
			db.Attributes[name] = a
		}
	}
	s.Attributes["database"] = db
}

// validateDatabaseClass fails the plan when the configured database block
// sets fields of the other class, or an unknown class. The API answers 400
// for both. It reads the configuration: the plan also holds prior values.
func validateDatabaseClass(ctx context.Context, config tfsdk.Config) diag.Diagnostics {
	var diags diag.Diagnostics
	var db resource_application.DatabaseValue
	if config.GetAttribute(ctx, path.Root("database"), &db).HasError() || db.IsNull() || db.IsUnknown() {
		return diags
	}
	class := "rds-instance"
	if isKnown(db.Class) {
		class = db.Class.ValueString()
	}
	p := path.Root("database")
	switch class {
	case auroraServerlessClass:
		for name, v := range map[string]bool{"instance_class": isKnown(db.InstanceClass), "storage_gb": isKnown(db.StorageGb), "multi_az": isKnown(db.MultiAz)} {
			if v {
				diags.AddAttributeError(p.AtName(name), "Attribute does not apply",
					name+" applies to class rds-instance only. An aurora-serverless database is sized by max_acu.")
			}
		}
	case "rds-instance":
		if isKnown(db.MaxAcu) {
			diags.AddAttributeError(p.AtName("max_acu"), "Attribute does not apply",
				"max_acu applies to class aurora-serverless only. Set class = \"aurora-serverless\", or size the RDS instance with instance_class and storage_gb.")
		}
	default:
		diags.AddAttributeError(p.AtName("class"), "Invalid database class",
			"class must be rds-instance or aurora-serverless, got "+class+".")
	}
	return diags
}
