package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"
)

// The optional schedule of a rule (API 4.37). Omit it on a PATCH to keep the
// stored schedule; null clears it. The API stores day names in lower case and
// returns weekly and once as lists, empty when none were sent.

// ruleScheduleDays are the day names the API accepts and stores.
var ruleScheduleDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// ruleScheduleField reads and writes the schedule of one rule model. Each
// rule package generates its own ScheduleValue type, so the model access is
// a closure. The zero value is not bound: the helpers then do nothing.
type ruleScheduleField struct {
	get       func() basetypes.ObjectValuable
	set       func(context.Context, types.Object) diag.Diagnostics
	attrTypes map[string]attr.Type
}

// scheduleObjectType is the generated ScheduleType of a rule package.
type scheduleObjectType interface {
	basetypes.ObjectTypable
	AttributeTypes() map[string]attr.Type
}

// scheduleField binds the schedule attribute of a rule model.
func scheduleField[V basetypes.ObjectValuable](p *V, typ scheduleObjectType) ruleScheduleField {
	return ruleScheduleField{
		get: func() basetypes.ObjectValuable { return *p },
		set: func(ctx context.Context, o types.Object) diag.Diagnostics {
			if o.IsNull() {
				var null V // the generated zero value is null (attr.ValueStateNull is 0)
				*p = null
				return nil
			}
			v, diags := typ.ValueFromObject(ctx, o)
			if cv, ok := v.(V); ok && !diags.HasError() {
				*p = cv
			}
			return diags
		},
		attrTypes: typ.AttributeTypes(),
	}
}

type ruleScheduleModel struct {
	Mode     types.String `tfsdk:"mode"`
	Timezone types.String `tfsdk:"timezone"`
	Weekly   types.List   `tfsdk:"weekly"`
	Once     types.List   `tfsdk:"once"`
}

type ruleScheduleWeekly struct {
	Days  []string `tfsdk:"days"`
	Start string   `tfsdk:"start"`
	End   string   `tfsdk:"end"`
}

type ruleScheduleOnce struct {
	Start string `tfsdk:"start"`
	End   string `tfsdk:"end"`
}

// ruleScheduleRequest is the part of every V2Rule*Request that sets the schedule.
type ruleScheduleRequest interface {
	SetSchedule(quantadmingo.V2RuleSchedule)
}

// clearRuleSchedule sends schedule: null. The auth, bot challenge, header and
// serve static requests are allOf compositions in the spec, and the generator
// drops nullable there, so they have no SetScheduleNil. Their
// AdditionalProperties go into the JSON after the fields: a nil entry sends null.
func clearRuleSchedule(req ruleScheduleRequest) {
	switch r := req.(type) {
	case interface{ SetScheduleNil() }:
		r.SetScheduleNil()
	case *quantadmingo.V2RuleAuthRequest:
		r.AdditionalProperties = withNullSchedule(r.AdditionalProperties)
	case *quantadmingo.V2RuleBotChallengeRequest:
		r.AdditionalProperties = withNullSchedule(r.AdditionalProperties)
	case *quantadmingo.V2RuleHeaderRequest:
		r.AdditionalProperties = withNullSchedule(r.AdditionalProperties)
	case *quantadmingo.V2RuleServeStaticRequest:
		r.AdditionalProperties = withNullSchedule(r.AdditionalProperties)
	}
}

func withNullSchedule(props map[string]interface{}) map[string]interface{} {
	if props == nil {
		props = map[string]interface{}{}
	}
	props["schedule"] = nil
	return props
}

// ruleScheduleResponse is the part of every V2Rule* response that returns it.
type ruleScheduleResponse interface {
	GetScheduleOk() (*quantadmingo.V2RuleSchedule, bool)
}

// optionalRuleSchedule makes schedule, weekly and once Optional only, so that
// removing the schedule from the configuration clears it, and accepts only the
// lower-case day names the API stores. Call it before addUseStateForUnknown.
func optionalRuleSchedule(attrs map[string]schema.Attribute) {
	s, ok := attrs["schedule"].(schema.SingleNestedAttribute)
	if !ok {
		return
	}
	s.Computed = false
	for _, name := range []string{"weekly", "once"} {
		if l, ok := s.Attributes[name].(schema.ListNestedAttribute); ok {
			l.Computed = false
			s.Attributes[name] = l
		}
	}
	if w, ok := s.Attributes["weekly"].(schema.ListNestedAttribute); ok {
		if days, ok := w.NestedObject.Attributes["days"].(schema.ListAttribute); ok {
			days.Validators = append(days.Validators, listvalidator.ValueStringsAre(stringvalidator.OneOf(ruleScheduleDays...)))
			w.NestedObject.Attributes["days"] = days
		}
		s.Attributes["weekly"] = w
	}
	attrs["schedule"] = s
}

// buildRuleSchedule sends the configured schedule, or null when the
// configuration has none (null clears a stored schedule; on create the API
// ignores it).
func buildRuleSchedule(ctx context.Context, f ruleScheduleField, req ruleScheduleRequest) diag.Diagnostics {
	if f.get == nil {
		return nil
	}
	obj, diags := f.get().ToObjectValue(ctx)
	if diags.HasError() || obj.IsUnknown() {
		return diags
	}
	if obj.IsNull() {
		clearRuleSchedule(req)
		return diags
	}
	var m ruleScheduleModel
	diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return diags
	}
	s, d := m.toAPI(ctx)
	diags.Append(d...)
	if !diags.HasError() {
		req.SetSchedule(s)
	}
	return diags
}

func (m ruleScheduleModel) toAPI(ctx context.Context) (quantadmingo.V2RuleSchedule, diag.Diagnostics) {
	var diags diag.Diagnostics
	s := quantadmingo.NewV2RuleSchedule(m.Timezone.ValueString(), m.Mode.ValueString())
	var weekly []ruleScheduleWeekly
	if isKnown(m.Weekly) {
		diags.Append(m.Weekly.ElementsAs(ctx, &weekly, false)...)
	}
	for _, w := range weekly {
		s.Weekly = append(s.Weekly, *quantadmingo.NewV2RuleScheduleWeeklyInner(w.Days, w.Start, w.End))
	}
	var once []ruleScheduleOnce
	if isKnown(m.Once) {
		diags.Append(m.Once.ElementsAs(ctx, &once, false)...)
	}
	for _, o := range once {
		s.Once = append(s.Once, *quantadmingo.NewV2RuleScheduleOnceInner(o.Start, o.End))
	}
	return *s, diags
}

// setRuleScheduleFromAPI reads the schedule back. An empty weekly or once
// list reads as null, unless the prior value is an empty list.
func setRuleScheduleFromAPI(ctx context.Context, api ruleScheduleResponse, f ruleScheduleField) diag.Diagnostics {
	if f.get == nil {
		return nil
	}
	s, ok := api.GetScheduleOk()
	if !ok || s == nil {
		return f.set(ctx, types.ObjectNull(f.attrTypes))
	}
	prior, diags := f.get().ToObjectValue(ctx)
	if diags.HasError() {
		return diags
	}
	weekly := make([]ruleScheduleWeekly, 0, len(s.Weekly))
	for _, w := range s.Weekly {
		weekly = append(weekly, ruleScheduleWeekly{Days: w.Days, Start: w.Start, End: w.End})
	}
	once := make([]ruleScheduleOnce, 0, len(s.Once))
	for _, o := range s.Once {
		once = append(once, ruleScheduleOnce{Start: o.Start, End: o.End})
	}
	weeklyList, d := scheduleList(ctx, f.attrTypes["weekly"], weekly, prior, "weekly")
	diags.Append(d...)
	onceList, d := scheduleList(ctx, f.attrTypes["once"], once, prior, "once")
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	obj, d := types.ObjectValue(f.attrTypes, map[string]attr.Value{
		"mode":     types.StringValue(s.Mode),
		"timezone": types.StringValue(s.Timezone),
		"weekly":   weeklyList,
		"once":     onceList,
	})
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	return f.set(ctx, obj)
}

// scheduleList is the list for state: the API items, or, when there are none,
// an empty list if the prior value is one and null otherwise.
func scheduleList[T any](ctx context.Context, listType attr.Type, items []T, prior types.Object, name string) (types.List, diag.Diagnostics) {
	elemType := listType.(attr.TypeWithElementType).ElementType()
	if len(items) > 0 {
		return types.ListValueFrom(ctx, elemType, items)
	}
	if p, ok := prior.Attributes()[name].(basetypes.ListValue); ok && isKnown(p) && len(p.Elements()) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	return types.ListNull(elemType), nil
}
