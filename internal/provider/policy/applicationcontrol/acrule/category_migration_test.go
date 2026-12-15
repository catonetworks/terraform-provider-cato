package acrule

import (
	"context"
	"encoding/json"
	"testing"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

func TestApplicationControlCategoryMigrationWarning(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		ruleType cato_models.ApplicationControlRuleType
		ref      idname.Ref
		want     string
	}{
		{cato_models.ApplicationControlRuleTypeApplication, idname.Ref{Name: types.StringValue("Category One")}, `{ name = "Group One" }`},
		{cato_models.ApplicationControlRuleTypeData, idname.Ref{ID: types.StringValue("category-1")}, `{ id = "group-1" }`},
		{cato_models.ApplicationControlRuleTypeFile, idname.Ref{Name: types.StringValue("Category One")}, `{ name = "Group One" }`},
	} {
		t.Run(string(tc.ruleType), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			block := acTypedRuleBlock(tc.ruleType)
			config := categoryWirePlan(t, tc.ruleType, block, "custom_category", tc.ref)
			prior := categoryWirePlan(t, tc.ruleType, block, "custom_category", idname.Ref{
				ID: types.StringValue("category-1"), Name: types.StringValue("Category One"),
			})
			group, diags := types.SetValueFrom(ctx, idname.RefObjectType, []idname.Ref{{
				ID: types.StringValue("group-1"), Name: types.StringValue("Group One"),
			}})
			require.Empty(t, diags)
			rulePath := path.Root("rule")
			require.Empty(t, prior.SetAttribute(ctx, rulePath.AtName("id"), types.StringValue("rule-1")))
			require.Empty(t, prior.SetAttribute(ctx, rulePath.AtName(block).AtName("application").AtName("mapped_groups"), group))
			var rule types.Object
			require.Empty(t, prior.GetAttribute(ctx, rulePath, &rule))
			mapping := categorygroup.Mapping{{
				CustomCategoryID: "category-1", CustomCategoryName: "Category One", GroupID: "group-1", GroupAvailable: true,
			}}
			private := make(categoryMigrationPrivate)
			mapping.SaveRuleMigrationMappings(ctx, acCategoryScope(rule, block), "application", private, &diags)
			require.Empty(t, diags)
			require.Contains(t, private, categorygroup.MigrationMappingsKey)
			privateJSON, err := json.Marshal(private)
			require.NoError(t, err)
			checkApplicationCategoryPlanWarning(t, config.Raw, prior.Raw, privateJSON, tc.want)
		})
	}
}

type categoryMigrationPrivate map[string][]byte

func (p categoryMigrationPrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	p[key] = value
	return nil
}

type categoryMigrationProvider struct{ provider.Provider }

func (p categoryMigrationProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cato"
}

func (p categoryMigrationProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewApplicationControlRuleResource}
}

func checkApplicationCategoryPlanWarning(t *testing.T, config, prior tftypes.Value, private []byte, want string) {
	t.Helper()
	configValue, err := tfprotov6.NewDynamicValue(config.Type(), config)
	require.NoError(t, err)
	priorValue, err := tfprotov6.NewDynamicValue(prior.Type(), prior)
	require.NoError(t, err)
	protocol := providerserver.NewProtocol6(categoryMigrationProvider{})()
	response, err := protocol.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
		TypeName: "cato_application_control_rule", Config: &configValue, ProposedNewState: &configValue,
		PriorState: &priorValue, PriorPrivate: private,
	})
	require.NoError(t, err)
	var warnings []string
	for _, diagnostic := range response.Diagnostics {
		require.NotEqual(t, tfprotov6.DiagnosticSeverityError, diagnostic.Severity, "%s: %s", diagnostic.Summary, diagnostic.Detail)
		if diagnostic.Summary == "custom_category is deprecated" {
			warnings = append(warnings, diagnostic.Detail)
		}
	}
	require.Len(t, warnings, 1)
	require.Contains(t, warnings[0], want)
}
