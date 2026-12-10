package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"

	"github.com/quantcdn/terraform-provider-quant/v5/internal/resource_ai_agent"
)

// aiAgentModel adds response_format to the generated model. The generator
// ignores responseFormat because it holds any JSON Schema, so the provider
// owns it as a JSON string.
type aiAgentModel struct {
	resource_ai_agent.AiAgentModel
	ResponseFormat types.String `tfsdk:"response_format"`
}

const responseFormatDescription = "The item output schema for orchestration runs, as a JSON string: " +
	"`jsonencode({ type = \"json\", jsonSchema = { ... } })`. The API rejects unknown keys and any type other than \"json\". " +
	"Remove the attribute to remove the format from the agent."

func responseFormatAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		Description:         responseFormatDescription,
		MarkdownDescription: responseFormatDescription,
		Validators:          []validator.String{jsonObjectValidator{}},
	}
}

// setResponseFormatBody puts responseFormat in a request's additional
// properties: the SDK types cannot send null, and null removes the format.
// With clear false, an unset value sends nothing.
func setResponseFormatBody(props *map[string]interface{}, value types.String, clear bool) diag.Diagnostics {
	var diags diag.Diagnostics
	if !known(value) {
		if clear && value.IsNull() {
			setAdditional(props, nil)
		}
		return diags
	}
	var obj map[string]interface{}
	if err := json.Unmarshal([]byte(value.ValueString()), &obj); err != nil {
		diags.AddError("Invalid response_format", "response_format must be a JSON object: "+err.Error())
		return diags
	}
	setAdditional(props, obj)
	return diags
}

func setAdditional(props *map[string]interface{}, v interface{}) {
	if *props == nil {
		*props = map[string]interface{}{}
	}
	(*props)["responseFormat"] = v
}

// responseFormatFromMap reads responseFormat from a create or update answer.
// An answer without the key keeps the planned value.
func responseFormatFromMap(m map[string]interface{}, planned types.String) types.String {
	if _, ok := m["responseFormat"]; !ok {
		return planned
	}
	return normalizeJSONSchemaField(m, "responseFormat", planned)
}

// responseFormatFromRead reads responseFormat from GET. The state string is
// kept when it is the same JSON, so key order makes no diff.
func responseFormatFromRead(agent *quantadmingo.GetAIAgent200ResponseAgent, existing types.String) types.String {
	rf, ok := agent.GetResponseFormatOk()
	if !ok || rf == nil {
		return types.StringNull()
	}
	obj := map[string]interface{}{}
	for k, v := range rf.AdditionalProperties {
		obj[k] = v
	}
	if rf.Type != nil {
		obj["type"] = *rf.Type
	}
	if rf.JsonSchema != nil {
		obj["jsonSchema"] = rf.JsonSchema
	}
	return normalizeJSONSchemaField(map[string]interface{}{"responseFormat": obj}, "responseFormat", existing)
}

// jsonObjectValidator fails the plan when the value is not a JSON object.
type jsonObjectValidator struct{}

func (jsonObjectValidator) Description(context.Context) string {
	return "value must be a JSON object"
}

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (jsonObjectValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !known(req.ConfigValue) {
		return
	}
	var obj map[string]interface{}
	err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &obj)
	if err == nil && obj == nil {
		err = fmt.Errorf("got null")
	}
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object",
			fmt.Sprintf("The value must be a JSON object, for example jsonencode({ type = \"json\", jsonSchema = {} }): %v", err))
	}
}
