package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/policy/inet/ifrule"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/policy/tls/tlsrule"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/policy/wan/wfrule"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/policy/wan/wnwrule"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

func TestCustomCategoryMigrationWarningOnPolicyRules(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, field string
		newResource func() resource.Resource
		exceptions  bool
	}{
		{"cato_tls_rule", "application", tlsrule.NewTLSInspectionRuleResource, false},
		{"cato_wf_rule", "application", wfrule.NewWanFwRuleResource, true},
		{"cato_wnw_rule", "application", wnwrule.NewWanNetworkRuleResource, true},
		{"cato_if_rule", "destination", ifrule.NewInternetFwRuleResource, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if !tc.exceptions {
				checkCategoryMigrationWarnings(t, tc.name, tc.field, tc.newResource, nil, nil, "")
				return
			}
			for _, scenario := range []struct {
				name                        string
				configuredNames, priorNames []any
				wantException               string
			}{
				{"named", []any{"Example exception"}, []any{"Example exception"}, `exception "Example exception"`},
				{"unique unnamed", []any{nil}, []any{""}, "unnamed exception"},
				{"unnamed with API-assigned name", []any{nil}, []any{"API-assigned exception"}, "unnamed exception"},
				{"ambiguous prior unnamed", []any{nil}, []any{"", ""}, ""},
				{"ambiguous configured unnamed", []any{nil, nil}, []any{""}, ""},
				{"named prior belongs to named configuration", []any{"Example exception", nil},
					[]any{"Example exception"}, `exception "Example exception"`},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					checkCategoryMigrationWarnings(t, tc.name, tc.field, tc.newResource,
						scenario.configuredNames, scenario.priorNames, scenario.wantException)
				})
			}
		})
	}
}

func checkCategoryMigrationWarnings(
	t *testing.T, resourceName, field string, newResource func() resource.Resource,
	configuredNames, priorNames []any, wantException string,
) {
	t.Helper()
	ctx := t.Context()
	var schemaResponse resource.SchemaResponse
	newResource().Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	require.Empty(t, schemaResponse.Diagnostics)
	resourceType := schemaResponse.Schema.Type().TerraformType(ctx).(tftypes.Object)
	config := migrationPlanValue(t, resourceType, field, configuredNames, false)
	prior := migrationPlanValue(t, resourceType, field, priorNames, true)
	raw, err := prior.Unmarshal(resourceType)
	require.NoError(t, err)
	state := tfsdk.State{Schema: schemaResponse.Schema, Raw: raw}
	mapping := categorygroup.Mapping{
		{CustomCategoryID: "category-a", CustomCategoryName: "Category A", GroupID: "group-a", GroupAvailable: true},
		{CustomCategoryID: "category-b", CustomCategoryName: "Category B", GroupID: "group-b", GroupAvailable: true},
	}
	stored := make(migrationTestPrivateState)
	var diags diag.Diagnostics
	mapping.SaveMigrationMappings(ctx, state, field, stored, &diags)
	require.Empty(t, diags)
	private, err := json.Marshal(stored)
	require.NoError(t, err)
	server := providerserver.NewProtocol6(migrationTestProvider{newResource: newResource})()
	response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: resourceName, Config: &config, PriorState: &prior, ProposedNewState: &config, PriorPrivate: private,
	})
	require.NoError(t, err)
	var warnings []string
	for _, d := range response.Diagnostics {
		require.NotEqual(t, tfprotov6.DiagnosticSeverityError, d.Severity, "%s: %s", d.Summary, d.Detail)
		if d.Summary == "custom_category is deprecated" {
			warnings = append(warnings, d.Detail)
			require.Contains(t, d.Detail, "group = [\n  { id = \"group-a\" },\n  { name = \"Group B\" },\n]")
		}
	}
	locations := strings.Join(warnings, "\n")
	require.Contains(t, locations, "rule "+field)
	if wantException != "" {
		require.Len(t, warnings, 2)
		require.Contains(t, locations, wantException)
	} else {
		require.Len(t, warnings, 1)
	}
	rawPlan, err := response.PlannedState.Unmarshal(resourceType)
	require.NoError(t, err)
	plan := tfsdk.Plan{Schema: schemaResponse.Schema, Raw: rawPlan}
	var mappedGroups types.Set
	require.Empty(t, plan.GetAttribute(ctx, path.Root("rule").AtName(field).AtName("mapped_groups"), &mappedGroups))
	require.True(t, mappedGroups.IsUnknown(), "an update can change the available category mappings")
}

func migrationPlanValue(t *testing.T, resourceType tftypes.Object, field string, exceptionNames []any, resolved bool) tfprotov6.DynamicValue {
	t.Helper()
	ruleType := resourceType.AttributeTypes["rule"].(tftypes.Object)
	criteria := func(objectType tftypes.Object) tftypes.Value {
		categoriesType := objectType.AttributeTypes["custom_category"].(tftypes.Set)
		categories := migrationReferences(categoriesType, "category-a", nil, nil, "Category B")
		fields := map[string]tftypes.Value{"custom_category": categories}
		if resolved {
			fields["custom_category"] = migrationReferences(categoriesType, "category-a", "Category A", "category-b", "Category B")
			groupsType := objectType.AttributeTypes["mapped_groups"].(tftypes.Set)
			fields["mapped_groups"] = migrationReferences(groupsType, "group-b", "Group B", "group-a", "Group A")
		}
		return migrationObject(objectType, fields)
	}
	ruleFields := map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, "Example rule"),
		field:  criteria(ruleType.AttributeTypes[field].(tftypes.Object)),
	}
	if resolved {
		ruleFields["id"] = tftypes.NewValue(tftypes.String, "rule-id")
	}
	if len(exceptionNames) > 0 {
		set := ruleType.AttributeTypes["exceptions"].(tftypes.Set)
		objectType := set.ElementType.(tftypes.Object)
		sourceType := objectType.AttributeTypes["source"].(tftypes.Object)
		items := make([]tftypes.Value, 0, len(exceptionNames))
		for i, name := range exceptionNames {
			ip := tftypes.NewValue(tftypes.String, fmt.Sprintf("192.0.2.%d", i+1))
			items = append(items, migrationObject(objectType, map[string]tftypes.Value{
				"name": tftypes.NewValue(tftypes.String, name),
				field:  criteria(objectType.AttributeTypes[field].(tftypes.Object)),
				"source": migrationObject(sourceType, map[string]tftypes.Value{
					"ip": tftypes.NewValue(sourceType.AttributeTypes["ip"], []tftypes.Value{ip}),
				}),
			}))
		}
		ruleFields["exceptions"] = tftypes.NewValue(set, items)
	}
	raw := migrationObject(resourceType, map[string]tftypes.Value{"rule": migrationObject(ruleType, ruleFields)})
	result, err := tfprotov6.NewDynamicValue(resourceType, raw)
	require.NoError(t, err)
	return result
}

func migrationReferences(set tftypes.Set, firstID, firstName, secondID, secondName any) tftypes.Value {
	itemType := set.ElementType.(tftypes.Object)
	ref := func(id, name any) tftypes.Value {
		return migrationObject(itemType, map[string]tftypes.Value{
			"id": tftypes.NewValue(tftypes.String, id), "name": tftypes.NewValue(tftypes.String, name),
		})
	}
	return tftypes.NewValue(set, []tftypes.Value{ref(firstID, firstName), ref(secondID, secondName)})
}

func migrationObject(objectType tftypes.Object, fields map[string]tftypes.Value) tftypes.Value {
	for field, fieldType := range objectType.AttributeTypes {
		if _, present := fields[field]; !present {
			fields[field] = tftypes.NewValue(fieldType, nil)
		}
	}
	return tftypes.NewValue(objectType, fields)
}

type migrationTestProvider struct {
	provider.Provider
	newResource func() resource.Resource
}

func (migrationTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cato"
}

func (p migrationTestProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{p.newResource}
}

type migrationTestPrivateState map[string][]byte

func (s migrationTestPrivateState) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	s[key] = value
	return nil
}
