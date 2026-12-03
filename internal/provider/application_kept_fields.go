package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_application"
)

// GET .../applications/{app} returns neither composeDefinition nor database:
// both are create inputs. Read keeps the configured value, so a refresh does
// not show a change. After create, unknown computed parts become null.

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
