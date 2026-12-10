package provider

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_application"
)

// dbValue builds a database block with the given attributes set and the
// rest null.
func dbValue(t *testing.T, set map[string]attr.Value) resource_application.DatabaseValue {
	t.Helper()
	ctx := context.Background()
	types_ := resource_application.DatabaseValue{}.AttributeTypes(ctx)
	vals := map[string]attr.Value{}
	for name, typ := range types_ {
		v, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(typ.TerraformType(ctx), nil))
		if err != nil {
			t.Fatal(err)
		}
		vals[name] = v
	}
	for name, v := range set {
		vals[name] = v
	}
	return resource_application.NewDatabaseValueMust(types_, vals)
}

func TestCreateDatabaseRequestSendsOnlySetFields(t *testing.T) {
	db, ok := createDatabaseRequest(dbValue(t, map[string]attr.Value{"engine": types.StringValue("postgres")}))
	if !ok {
		t.Fatal("ok = false")
	}
	body, _ := json.Marshal(db)
	if string(body) != `{"engine":"postgres"}` {
		t.Fatalf("body = %s: an RDS create must not carry the SDK defaults (class, maxAcu)", body)
	}

	db, _ = createDatabaseRequest(dbValue(t, map[string]attr.Value{
		"class": types.StringValue("aurora-serverless"), "max_acu": types.NumberValue(big.NewFloat(2.5)),
	}))
	body, _ = json.Marshal(db)
	if string(body) != `{"class":"aurora-serverless","maxAcu":2.5}` {
		t.Fatalf("body = %s", body)
	}

	if _, ok := createDatabaseRequest(resource_application.NewDatabaseValueNull()); ok {
		t.Fatal("a null block must send no database")
	}
}

func appConfigWithDatabase(t *testing.T, db resource_application.DatabaseValue) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	sresp := &resource.SchemaResponse{}
	(&applicationResource{}).Schema(ctx, resource.SchemaRequest{}, sresp)
	objType := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	nulls := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		nulls[name] = tftypes.NewValue(typ, nil)
	}
	plan := tfsdk.Plan{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, nulls)}
	if d := plan.SetAttribute(ctx, path.Root("database"), db); d.HasError() {
		t.Fatal(d)
	}
	return tfsdk.Config(plan)
}

func TestValidateDatabaseClass(t *testing.T) {
	cases := []struct {
		name string
		set  map[string]attr.Value
		want string
	}{
		{"rds default", map[string]attr.Value{"instance_class": types.StringValue("db.t4g.small")}, ""},
		{"serverless", map[string]attr.Value{"class": types.StringValue("aurora-serverless"), "max_acu": types.NumberValue(big.NewFloat(4))}, ""},
		{"serverless with storage", map[string]attr.Value{"class": types.StringValue("aurora-serverless"), "storage_gb": types.Int64Value(40)}, "storage_gb applies to class rds-instance only"},
		{"rds with max_acu", map[string]attr.Value{"max_acu": types.NumberValue(big.NewFloat(4))}, "max_acu applies to class aurora-serverless only"},
		{"unknown class", map[string]attr.Value{"class": types.StringValue("aurora")}, "class must be rds-instance or aurora-serverless"},
	}
	for _, c := range cases {
		d := validateDatabaseClass(context.Background(), appConfigWithDatabase(t, dbValue(t, c.set)))
		got := ""
		if d.HasError() {
			got = d.Errors()[0].Detail()
		}
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: error %q, want %q", c.name, got, c.want)
		}
	}
}

func TestApplicationDatabaseBlockHasNoClassDefaults(t *testing.T) {
	sresp := &resource.SchemaResponse{}
	(&applicationResource{}).Schema(context.Background(), resource.SchemaRequest{}, sresp)
	db := sresp.Schema.Attributes["database"].(schema.SingleNestedAttribute)
	for _, name := range databaseDefaultedAttrs {
		var hasDefault bool
		switch a := db.Attributes[name].(type) {
		case schema.StringAttribute:
			hasDefault = a.Default != nil
		case schema.Int64Attribute:
			hasDefault = a.Default != nil
		case schema.BoolAttribute:
			hasDefault = a.Default != nil
		default:
			t.Fatalf("%s: unexpected type %T", name, a)
		}
		if hasDefault {
			t.Errorf("database.%s still has a default", name)
		}
	}
}
