package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const testResponseFormat = `{"type":"json","jsonSchema":{"type":"object","properties":{"score":{"type":"number"}}}}`

// rfAgentServer answers create, update and read with an agent that carries
// stored, and records each request body by method.
func rfAgentServer(t *testing.T, stored string, sent map[string]map[string]any) *httptest.Server {
	t.Helper()
	agent := `{"agentId":"agent-1","name":"A","description":"d","systemPrompt":"p","modelId":"m"`
	if stored != "" {
		agent += `,"responseFormat":` + stored
	}
	agent += `}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.Body != nil {
			body, _ := io.ReadAll(req.Body)
			m := map[string]any{}
			_ = json.Unmarshal(body, &m)
			sent[req.Method] = m
		}
		_, _ = w.Write([]byte(`{"success":true,"agent":` + agent + `}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAiAgentCreateSendsResponseFormatAsObject(t *testing.T) {
	sent := map[string]map[string]any{}
	r := &aiAgentResource{client: testKVClient(rfAgentServer(t, testResponseFormat, sent))}
	data := agentPlan(types.StringNull())
	data.ResponseFormat = types.StringValue(testResponseFormat)

	if d := callAiAgentCreateAPI(context.Background(), r, &data); d.HasError() {
		t.Fatal(d)
	}
	rf, ok := sent[http.MethodPost]["responseFormat"].(map[string]any)
	if !ok || rf["type"] != "json" || rf["jsonSchema"] == nil {
		t.Fatalf("request responseFormat = %#v, want the object", sent[http.MethodPost]["responseFormat"])
	}
	if data.ResponseFormat.ValueString() != testResponseFormat {
		t.Fatalf("state response_format = %s", data.ResponseFormat)
	}
}

func TestAiAgentCreateWithoutResponseFormatSendsNone(t *testing.T) {
	sent := map[string]map[string]any{}
	r := &aiAgentResource{client: testKVClient(rfAgentServer(t, "", sent))}
	data := agentPlan(types.StringNull())
	data.ResponseFormat = types.StringNull()

	if d := callAiAgentCreateAPI(context.Background(), r, &data); d.HasError() {
		t.Fatal(d)
	}
	if _, ok := sent[http.MethodPost]["responseFormat"]; ok {
		t.Fatal("create sent responseFormat without a configured value")
	}
	if !data.ResponseFormat.IsNull() {
		t.Fatalf("state response_format = %s, want null", data.ResponseFormat)
	}
}

func TestAiAgentUpdateWithoutResponseFormatSendsNull(t *testing.T) {
	sent := map[string]map[string]any{}
	r := &aiAgentResource{client: testKVClient(rfAgentServer(t, "", sent))}
	data := agentPlan(types.StringNull())
	data.AgentId = types.StringValue("agent-1")
	data.ResponseFormat = types.StringNull()

	if d := callAiAgentUpdateAPI(context.Background(), r, &data); d.HasError() {
		t.Fatal(d)
	}
	v, ok := sent[http.MethodPut]["responseFormat"]
	if !ok || v != nil {
		t.Fatalf("update responseFormat = %#v (present %v), want null", v, ok)
	}
}

func TestAiAgentReadKeepsEquivalentResponseFormat(t *testing.T) {
	r := &aiAgentResource{client: testKVClient(rfAgentServer(t, testResponseFormat, map[string]map[string]any{}))}
	data := agentPlan(types.StringNull())
	data.AgentId = types.StringValue("agent-1")
	// Same JSON, other key order and spacing: the state string stays.
	userValue := `{ "jsonSchema": {"properties": {"score": {"type": "number"}}, "type": "object"}, "type": "json" }`
	data.ResponseFormat = types.StringValue(userValue)

	if d := callAiAgentReadAPI(context.Background(), r, &data); d.HasError() {
		t.Fatal(d)
	}
	if data.ResponseFormat.ValueString() != userValue {
		t.Fatalf("state response_format = %s, want the user's string", data.ResponseFormat)
	}
}

func TestAiAgentReadDetectsResponseFormatDrift(t *testing.T) {
	r := &aiAgentResource{client: testKVClient(rfAgentServer(t, "", map[string]map[string]any{}))}
	data := agentPlan(types.StringNull())
	data.AgentId = types.StringValue("agent-1")
	data.ResponseFormat = types.StringValue(testResponseFormat)

	if d := callAiAgentReadAPI(context.Background(), r, &data); d.HasError() {
		t.Fatal(d)
	}
	if !data.ResponseFormat.IsNull() {
		t.Fatalf("state response_format = %s, want null after the format was removed", data.ResponseFormat)
	}
}

func TestJSONObjectValidator(t *testing.T) {
	cases := map[string]bool{testResponseFormat: false, `[1]`: true, `null`: true, `not json`: true}
	for in, wantErr := range cases {
		resp := &validator.StringResponse{}
		jsonObjectValidator{}.ValidateString(context.Background(),
			validator.StringRequest{Path: path.Root("response_format"), ConfigValue: types.StringValue(in)}, resp)
		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("%s: error = %v, want %v", in, resp.Diagnostics.HasError(), wantErr)
		}
	}
}

// The framework must map the embedded generated model and response_format.
func TestAiAgentModelMatchesSchema(t *testing.T) {
	ctx := context.Background()
	sresp := &resource.SchemaResponse{}
	(&aiAgentResource{}).Schema(ctx, resource.SchemaRequest{}, sresp)
	objType := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	nulls := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		nulls[name] = tftypes.NewValue(typ, nil)
	}
	state := tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, nulls)}
	var data aiAgentModel
	if d := state.Get(ctx, &data); d.HasError() {
		t.Fatal(d)
	}
	data.ResponseFormat = types.StringValue(testResponseFormat)
	if d := state.Set(ctx, &data); d.HasError() {
		t.Fatal(d)
	}
	var got types.String
	if d := state.GetAttribute(ctx, path.Root("response_format"), &got); d.HasError() || got.ValueString() != testResponseFormat {
		t.Fatalf("response_format = %s, %v", got, d)
	}
}
