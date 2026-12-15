package ifrule

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/mocks"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policyrule"
)

func TestRuleAlertValidatorDescription(t *testing.T) {
	v := ruleAlertValidator{}
	got := v.Description(context.Background())

	if got == "" {
		t.Fatal("expected non-empty description")
	}
}

func TestRuleAlertValidatorMarkdownDescription(t *testing.T) {
	ctx := context.Background()
	v := ruleAlertValidator{}

	if got, want := v.MarkdownDescription(ctx), v.Description(ctx); got != want {
		t.Fatalf("expected markdown description to match description\nwant: %q\ngot:  %q", want, got)
	}
}

func TestRuleAlertValidatorValidateObjectSkipsNullAndUnknown(t *testing.T) {
	ctx := context.Background()
	v := ruleAlertValidator{}
	objectType := types.ObjectType{AttrTypes: policyrule.TrackingAlertAttrTypes}

	testCases := []struct {
		name  string
		value types.Object
	}{
		{name: "null", value: types.ObjectNull(policyrule.TrackingAlertAttrTypes)},
		{name: "unknown", value: types.ObjectUnknown(policyrule.TrackingAlertAttrTypes)},
		{name: "unknown_configured_type", value: types.ObjectUnknown(objectType.AttrTypes)},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &validator.ObjectResponse{}
			v.ValidateObject(ctx, validator.ObjectRequest{ConfigValue: tc.value}, resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("expected no diagnostics, got %+v", resp.Diagnostics)
			}
		})
	}
}

func TestRuleAlertValidatorValidateObjectRequiresEnabledAndFrequency(t *testing.T) {
	ctx := context.Background()
	v := ruleAlertValidator{}
	resp := &validator.ObjectResponse{}

	v.ValidateObject(ctx, validator.ObjectRequest{
		ConfigValue: types.ObjectValueMust(
			policyrule.TrackingAlertAttrTypes,
			map[string]attr.Value{
				"enabled":            types.BoolNull(),
				"frequency":          types.StringNull(),
				"subscription_group": types.SetNull(idname.RefObjectType),
				"webhook":            types.SetNull(idname.RefObjectType),
				"mailing_list":       types.SetNull(idname.RefObjectType),
			},
		),
	}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected diagnostics for missing enabled and frequency")
	}
	if got := len(resp.Diagnostics.Errors()); got != 2 {
		t.Fatalf("expected 2 validation errors, got %d", got)
	}
}

func TestRuleAlertValidatorValidateObjectAcceptsValidAlert(t *testing.T) {
	ctx := context.Background()
	v := ruleAlertValidator{}
	resp := &validator.ObjectResponse{}

	v.ValidateObject(ctx, validator.ObjectRequest{
		ConfigValue: types.ObjectValueMust(
			policyrule.TrackingAlertAttrTypes,
			map[string]attr.Value{
				"enabled":            types.BoolValue(true),
				"frequency":          types.StringValue("DAILY"),
				"subscription_group": types.SetNull(idname.RefObjectType),
				"webhook":            types.SetNull(idname.RefObjectType),
				"mailing_list":       types.SetNull(idname.RefObjectType),
			},
		),
	}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %+v", resp.Diagnostics)
	}
}

func TestInternetFirewallExceptionModifierResolvesUnknownCountryID(t *testing.T) {
	t.Parallel()
	ref := func(id types.String) types.Object {
		return types.ObjectValueMust(idname.RefAttrTypes, map[string]attr.Value{"name": types.StringValue("country-a"), "id": id})
	}
	exceptionTypes := map[string]attr.Type{"country": types.SetType{ElemType: idname.RefObjectType}}
	exception := func(id types.String) types.Set {
		country := types.SetValueMust(idname.RefObjectType, []attr.Value{ref(id)})
		object := types.ObjectValueMust(exceptionTypes, map[string]attr.Value{"country": country})
		return types.SetValueMust(types.ObjectType{AttrTypes: exceptionTypes}, []attr.Value{object})
	}
	config, plan := exception(types.StringNull()), exception(types.StringUnknown())
	resp := &planmodifier.SetResponse{PlanValue: plan}
	IfwExceptionsSetModifier().PlanModifySet(context.Background(), planmodifier.SetRequest{
		ConfigValue: config, PlanValue: plan, StateValue: types.SetNull(types.ObjectType{AttrTypes: exceptionTypes}),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, config.Equal(resp.PlanValue), "expected configured name to be retained and unknown ID resolved to null")
}

func TestInternetFirewallCustomCategoryMigrationWarning(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := GetInternetFwRuleSchema(ctx, t)
	tfType := s.Type().TerraformType(ctx)
	server := providerserver.NewProtocol6(categoryMigrationTestProvider{rule: NewInternetFwRuleResource()})()

	training := idname.Ref{ID: types.StringValue("cc-training"), Name: types.StringValue("Training")}
	support := idname.Ref{ID: types.StringValue("cc-support"), Name: types.StringValue("Support")}
	regional := idname.Ref{ID: types.StringValue("cc-regional"), Name: types.StringValue("Regional")}
	escalated := idname.Ref{ID: types.StringValue("cc-escalated"), Name: types.StringValue("Escalated")}
	byID := func(id string) idname.Ref { return idname.Ref{ID: types.StringValue(id)} }
	destination := func(categories, groups []idname.Ref) types.Object {
		attrs := emptyIfwDestinationObject().Attributes()
		for field, refs := range map[string][]idname.Ref{"custom_category": categories, "mapped_groups": groups} {
			if refs != nil {
				attrs[field] = destinationWithRefs(t, field, refs...).Attributes()[field]
			}
		}
		return types.ObjectValueMust(IfwDestAttrTypes, attrs)
	}
	model := func(dest, exceptionDest types.Object, exceptionName string) InternetFirewallRule {
		m := NewMinimalInternetFwRuleModel("rule-123")
		attrs := m.Rule.Attributes()
		attrs["destination"] = dest
		if exceptionName != "" {
			exceptions, diags := types.SetValueFrom(ctx, IfwExceptionObjectType, []PolicyPolicyInternetFirewallPolicyRulesRuleExceptions{{
				Name:             types.StringValue(exceptionName),
				Source:           emptyIfwSourceObject(),
				Country:          types.SetNull(idname.RefObjectType),
				Device:           types.SetNull(idname.RefObjectType),
				DeviceAttributes: types.ObjectNull(IfwDeviceAttrAttrTypes),
				DeviceOs:         types.ListNull(types.StringType),
				Destination:      exceptionDest,
				Service:          emptyIfwServiceObject(),
			}})
			require.Empty(t, diags)
			attrs["exceptions"] = exceptions
		}
		m.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)
		return m
	}
	encode := func(t *testing.T, model InternetFirewallRule) *tfprotov6.DynamicValue {
		t.Helper()
		state := tfsdk.State{Schema: s}
		require.Empty(t, state.Set(ctx, model))
		value, err := tfprotov6.NewDynamicValue(tfType, state.Raw)
		require.NoError(t, err)
		return &value
	}

	configured := destination([]idname.Ref{byID(training.ID.ValueString()), {Name: support.Name}}, nil)
	mapped := destination([]idname.Ref{support, training}, []idname.Ref{
		{ID: types.StringValue("group-support"), Name: types.StringValue(`Advanced "Support" ${team}`)},
		{ID: types.StringValue("group-training"), Name: types.StringValue("Workforce Training")},
	})
	legacy := destination([]idname.Ref{support, training}, nil)
	configuredException := destination([]idname.Ref{byID(regional.ID.ValueString()), {Name: escalated.Name}}, nil)
	shared := destination([]idname.Ref{regional, escalated}, []idname.Ref{
		{ID: types.StringValue("group-shared"), Name: types.StringValue("Managed Destinations")},
	})
	empty := emptyIfwDestinationObject()
	request := encode(t, model(configured, configuredException, "Exclude Support"))
	prior := encode(t, model(mapped, shared, "Exclude Support"))
	nullState, err := tfprotov6.NewDynamicValue(tfType, tftypes.NewValue(tfType, nil))
	require.NoError(t, err)
	priorPrivate, err := json.Marshal(map[string][]byte{
		categorygroup.MigrationMappingsKey: []byte(`{"id:cc-training":"group-training","name:Support":"group-support","id:cc-regional":"group-shared","name:Escalated":"group-shared"}`),
	})
	require.NoError(t, err)

	for _, tc := range []struct {
		name          string
		config, state *tfprotov6.DynamicValue
		private       []byte
		wantSnippets  []string
	}{
		{
			name: "rule and matching exception", config: request, state: prior, private: priorPrivate,
			wantSnippets: []string{
				"rule destination.\n\ngroup = [\n  { name = \"Advanced \\\"Support\\\" $${team}\" },\n  { id = \"group-training\" },\n]",
				"exception \"Exclude Support\".\n\ngroup = [\n  # The same group can be referenced as { name = \"Managed Destinations\" }.\n  { id = \"group-shared\" },\n]",
			},
		},
		{
			name: "older state with name references", state: prior,
			config: encode(t, model(destination([]idname.Ref{{Name: support.Name}, {Name: training.Name}}, nil), empty, "")),
			wantSnippets: []string{
				"rule destination.\n\ngroup = [\n  { name = \"Advanced \\\"Support\\\" $${team}\" },\n  { name = \"Workforce Training\" },\n]",
			},
		},
		{
			name: "older state with ID references", state: prior,
			config: encode(t, model(destination([]idname.Ref{byID(support.ID.ValueString()), byID(training.ID.ValueString())}, nil), empty, "")),
			wantSnippets: []string{
				"rule destination.\n\ngroup = [\n  { id = \"group-support\" },\n  { id = \"group-training\" },\n]",
			},
		},
		{name: "older state with mixed references", config: request, state: prior},
		{
			name: "missing group name for a named category", private: priorPrivate,
			config: encode(t, model(configured, empty, "")),
			state:  encode(t, model(destination([]idname.Ref{support, training}, []idname.Ref{byID("group-support"), byID("group-training")}), empty, "")),
		},
		{name: "first plan", config: request, state: &nullState},
		{name: "legacy categories", config: request, state: encode(t, model(legacy, legacy, "Exclude Support"))},
		{name: "removed categories", config: encode(t, model(empty, empty, "Exclude Support")), state: prior},
		{name: "changed selectors and new exception", config: encode(t, model(destination([]idname.Ref{{Name: support.Name}}, nil), configured, "New Exception")), state: prior},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
				TypeName: "cato_if_rule", Config: tc.config, ProposedNewState: tc.config, PriorState: tc.state, PriorPrivate: tc.private,
			})
			require.NoError(t, err)
			var details []string
			for _, d := range resp.Diagnostics {
				require.NotEqual(t, tfprotov6.DiagnosticSeverityError, d.Severity, "%s: %s", d.Summary, d.Detail)
				if d.Summary == "custom_category is deprecated" {
					require.Equal(t, tfprotov6.DiagnosticSeverityWarning, d.Severity)
					details = append(details, d.Detail)
				}
			}
			require.Len(t, details, len(tc.wantSnippets))
			for _, snippet := range tc.wantSnippets {
				require.Contains(t, strings.Join(details, "\n"), snippet)
			}
		})
	}
}

func TestInternetFirewallRefreshStoresCategoryGroupIDs(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	api := mocks.NewInternetFirewallPolicyClient(t)
	api.EXPECT().PolicyInternetFirewall(mock.Anything, mock.Anything, "account-123").
		Return(destinationReferencePolicyResponse("group"), nil).Once()
	api.EXPECT().GroupsCustomCategoryToGroupsMapping(mock.Anything, "account-123", cato_models.PagingInput{Limit: 100}).
		Return(categoryMappingResponse(), nil).Once()
	api.EXPECT().PolicyInternetFirewallDestinationGroups(mock.Anything, "account-123", "rule-123").
		Return(destinationReferenceGroupResponse(), nil).Once()
	rule := &InternetFwRuleResource{Client: &catoclient.Service{AccountId: "account-123"}, IfwClient: api}
	server := providerserver.NewProtocol6(categoryMigrationTestProvider{rule: rule})()

	s := GetInternetFwRuleSchema(ctx, t)
	state := tfsdk.State{Schema: s}
	model := ruleModelWithDestinationRefs(t, "custom_category", cato_models.ObjectRefByID)
	attrs := model.Rule.Attributes()
	attrs["id"] = types.StringValue("rule-123")
	model.Rule = types.ObjectValueMust(InternetFirewallRuleRuleAttrTypes, attrs)
	require.Empty(t, state.Set(ctx, model))
	prior, err := tfprotov6.NewDynamicValue(s.Type().TerraformType(ctx), state.Raw)
	require.NoError(t, err)
	response, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "cato_if_rule", CurrentState: &prior})
	require.NoError(t, err)
	require.Empty(t, response.Diagnostics)
	var private map[string][]byte
	require.NoError(t, json.Unmarshal(response.Private, &private))
	require.JSONEq(t, `{"id:cc-training":"group-training","name:Training":"group-training",
		"id:cc-support":"group-support","name:Support":"group-support"}`, string(private[categorygroup.MigrationMappingsKey]))
}

type categoryMigrationTestProvider struct {
	provider.Provider
	rule resource.Resource
}

func (categoryMigrationTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cato"
}

func (p categoryMigrationTestProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return p.rule }}
}
