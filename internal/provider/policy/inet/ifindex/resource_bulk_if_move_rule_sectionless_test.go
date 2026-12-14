package ifindex

import (
	"context"
	"encoding/json"
	"testing"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/mocks"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

// TestMoveIfwRulesAndSections_sectionlessPolicyUsesPerRuleMoves covers a
// main-policy-root ("sectionless") Internet Firewall policy: rule_data rows
// with section_name "" must not be sent through reorderPolicy (whose input is
// sections-only), no phantom "Default Outbound Internet" section may be
// created, and each root rule is positioned with moveRule LAST_IN_POLICY in
// index_in_section order.
func TestMoveIfwRulesAndSections_sectionlessPolicyUsesPerRuleMoves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const accountID = "account-123"

	api := mocks.NewInternetFirewallBulkPolicyClient(t)
	res := &ifwRulesIndexResource{client: &catoclient.Service{AccountId: accountID}, apiClient: api}

	var sections cato_go_sdk.IfwSectionsIndexPolicy
	require.NoError(t, json.Unmarshal(
		[]byte(`{"policy":{"internetFirewall":{"policy":{"sections":[]}}}}`), &sections))
	var rules cato_go_sdk.IfwRulesIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"internetFirewall":{"policy":{"rules":[
		{"rule":{"id":"r1","name":"RBI Default Rule","index":1,"enabled":true,"section":{"id":"","name":""}}},
		{"rule":{"id":"r2","name":"Block Risky Apps","index":2,"enabled":true,"section":{"id":"","name":""}}}
	]}}}}`), &rules))
	var moved cato_go_sdk.PolicyInternetFirewallMoveRule
	require.NoError(t, json.Unmarshal(
		[]byte(`{"policy":{"internetFirewall":{"moveRule":{"status":"SUCCESS"}}}}`), &moved))

	// Initial snapshot + one reorder-loop snapshot. No AddSection, no
	// ReorderPolicy expectations: any call to either fails the test.
	api.EXPECT().PolicyInternetFirewallSectionsIndex(mock.Anything, accountID).Return(&sections, nil).Times(2)
	api.EXPECT().PolicyInternetFirewallRulesIndex(mock.Anything, accountID).Return(&rules, nil).Times(2)

	var movedIDs []string
	api.EXPECT().PolicyInternetFirewallMoveRule(mock.Anything, mock.Anything, mock.Anything, accountID).
		Run(func(_ context.Context, _ *cato_models.InternetFirewallPolicyMutationInput, in cato_models.PolicyMoveRuleInput, _ string, _ ...clientv2.RequestInterceptor) {
			movedIDs = append(movedIDs, in.ID)
			require.NotNil(t, in.To)
			require.NotNil(t, in.To.Position)
			require.Equal(t, cato_models.PolicyRulePositionEnumLastInPolicy, *in.To.Position)
			require.Nil(t, in.To.Ref)
		}).
		Return(&moved, nil).Times(2)
	api.EXPECT().PolicyInternetFirewallPublishPolicyRevision(mock.Anything, mock.Anything, mock.Anything, accountID).
		Return(nil, nil).Once()

	ruleData, diags := types.MapValueFrom(ctx, IfwRuleIndexResourceObjectTypes, map[string]IfwRulesRuleItemIndex{
		"RBI Default Rule": {
			RuleName: types.StringValue("RBI Default Rule"), SectionName: types.StringValue(""),
			IndexInSection: types.Int64Value(1),
		},
		"Block Risky Apps": {
			RuleName: types.StringValue("Block Risky Apps"), SectionName: types.StringValue(""),
			IndexInSection: types.Int64Value(2),
		},
	})
	require.False(t, diags.HasError(), "%v", diags)
	plan := IfwRulesIndex{
		RuleData:    ruleData,
		SectionData: types.MapNull(IfwSectionIndexResourceObjectTypes),
	}

	_, ruleObjects, outDiags, err := res.moveIfwRulesAndSections(ctx, plan)
	require.NoError(t, err)
	require.False(t, outDiags.HasError(), "%v", outDiags)

	// Root rules moved individually, in index_in_section order.
	require.Equal(t, []string{"r1", "r2"}, movedIDs)

	// section_name "" round-trips into state.
	var stateRule IfwRulesRuleItemIndex
	obj := ruleObjects.Elements()["RBI Default Rule"].(types.Object)
	asDiags := obj.As(ctx, &stateRule, basetypes.ObjectAsOptions{})
	require.False(t, asDiags.HasError(), "%v", asDiags)
	require.Equal(t, "", stateRule.SectionName.ValueString())
	require.Equal(t, "r1", stateRule.ID.ValueString())
}

func TestMoveIfwRulesAndSectionsRejectsSystemRootRule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api := mocks.NewInternetFirewallBulkPolicyClient(t)
	res := &ifwRulesIndexResource{client: &catoclient.Service{AccountId: "account-123"}, apiClient: api}
	var sections cato_go_sdk.IfwSectionsIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"internetFirewall":{"policy":{"sections":[]}}}}`), &sections))
	var rules cato_go_sdk.IfwRulesIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"internetFirewall":{"policy":{"rules":[{"rule":{"id":"system-1","name":"System rule","index":1,"enabled":true,"section":{"id":"","name":""}},"properties":["SYSTEM"]}]}}}}`), &rules))
	api.EXPECT().PolicyInternetFirewallSectionsIndex(mock.Anything, "account-123").Return(&sections, nil).Times(2)
	api.EXPECT().PolicyInternetFirewallRulesIndex(mock.Anything, "account-123").Return(&rules, nil).Times(2)
	ruleData, diags := types.MapValueFrom(ctx, IfwRuleIndexResourceObjectTypes, map[string]IfwRulesRuleItemIndex{
		"System rule": {RuleName: types.StringValue("System rule"), SectionName: types.StringValue(""), IndexInSection: types.Int64Value(1)},
	})
	require.False(t, diags.HasError(), "%v", diags)
	_, _, outDiags, err := res.moveIfwRulesAndSections(ctx, IfwRulesIndex{RuleData: ruleData, SectionData: types.MapNull(IfwSectionIndexResourceObjectTypes)})
	require.ErrorContains(t, err, "system rule")
	require.True(t, outDiags.HasError())
}
