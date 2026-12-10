package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_application"
)

// GET .../applications/{app} returns neither composeDefinition nor database:
// both are create inputs. Read keeps the configured value, so a refresh does
// not show a change. After create, unknown computed parts become null.

// keptCapacity is min_capacity or max_capacity for state. get-app-details
// returns neither, so the prior value (the configured value or the default 1)
// is kept when the API has none.
func keptCapacity(api *int32, prior types.Int64) types.Int64 {
	if api != nil {
		return types.Int64Value(int64(*api))
	}
	if isKnown(prior) {
		return prior
	}
	return types.Int64Null()
}

// keptComposeDefinition is the compose_definition to store when the API
// returns none.
func keptComposeDefinition(ctx context.Context, prior resource_application.ComposeDefinitionValue) resource_application.ComposeDefinitionValue {
	if prior.IsNull() || prior.IsUnknown() {
		return resource_application.NewComposeDefinitionValueNull()
	}
	if v, ok := withoutUnknowns(ctx, prior).(resource_application.ComposeDefinitionValue); ok {
		return v
	}
	return prior
}

// keptDatabase is the database to store when the API returns none.
func keptDatabase(ctx context.Context, prior resource_application.DatabaseValue) resource_application.DatabaseValue {
	if prior.IsNull() || prior.IsUnknown() {
		return resource_application.NewDatabaseValueNull()
	}
	if v, ok := withoutUnknowns(ctx, prior).(resource_application.DatabaseValue); ok {
		return v
	}
	return prior
}

// withoutUnknowns returns v with every unknown value, at any depth, set to a
// null of the same type. The value keeps its custom type. On an error it
// returns v unchanged.
func withoutUnknowns(ctx context.Context, v attr.Value) attr.Value {
	tv, err := v.ToTerraformValue(ctx)
	if err != nil {
		return v
	}
	known, err := tftypes.Transform(tv, func(_ *tftypes.AttributePath, x tftypes.Value) (tftypes.Value, error) {
		if !x.IsKnown() {
			return tftypes.NewValue(x.Type(), nil), nil
		}
		return x, nil
	})
	if err != nil {
		return v
	}
	out, err := v.Type(ctx).ValueFromTerraform(ctx, known)
	if err != nil {
		return v
	}
	return out
}

var _ resource.ResourceWithModifyPlan = &applicationResource{}

// createOnlyApplicationAttrs go to the API only when the application is
// created. The API has no update for them and does not return them.
var createOnlyApplicationAttrs = []string{"compose_definition", "database"}

// ModifyPlan warns when a plan changes a create-only attribute of an existing
// application: the change goes into the state and does nothing on the platform.
func (r *applicationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	resp.Diagnostics.Append(validateDatabaseClass(ctx, req.Config)...)
	if req.State.Raw.IsNull() {
		return
	}
	for _, name := range createOnlyApplicationAttrs {
		if createOnlyAttrChanged(ctx, req, path.Root(name)) {
			resp.Diagnostics.AddAttributeWarning(path.Root(name), "Change has no effect on the platform",
				name+" is used only when the application is created. The new value is stored in the state, but the application does not change. "+
					"Change containers with quant_environment, and the database size with quant_application_database.")
		}
	}
}

func createOnlyAttrChanged(ctx context.Context, req resource.ModifyPlanRequest, p path.Path) bool {
	var planned, prior attr.Value
	if req.Plan.GetAttribute(ctx, p, &planned).HasError() || req.State.GetAttribute(ctx, p, &prior).HasError() {
		return false
	}
	if planned == nil || prior == nil || prior.IsNull() || planned.IsUnknown() {
		return false
	}
	return !equalIgnoringUnknowns(ctx, planned, prior)
}

// equalIgnoringUnknowns compares a planned value with the prior one. An
// unknown part of the plan (a nested computed value) matches the prior value.
func equalIgnoringUnknowns(ctx context.Context, planned, prior attr.Value) bool {
	ptv, err := planned.ToTerraformValue(ctx)
	if err != nil {
		return false
	}
	rtv, err := prior.ToTerraformValue(ctx)
	if err != nil {
		return false
	}
	filled, err := tftypes.Transform(ptv, func(p *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		return priorIfUnknown(rtv, p, v), nil
	})
	return err == nil && filled.Equal(rtv)
}

func priorIfUnknown(prior tftypes.Value, p *tftypes.AttributePath, v tftypes.Value) tftypes.Value {
	if v.IsKnown() {
		return v
	}
	found, _, err := tftypes.WalkAttributePath(prior, p)
	if pv, ok := found.(tftypes.Value); ok && err == nil {
		return pv
	}
	return v
}
