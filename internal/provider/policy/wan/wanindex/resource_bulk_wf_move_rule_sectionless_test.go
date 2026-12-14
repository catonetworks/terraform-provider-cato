package wanindex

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

// TestMoveWanRulesAndSections_sectionlessPolicyUsesPerRuleMoves covers a
// main-policy-root ("sectionless") WAN Firewall policy: rule_data rows with
// section_name "" must not be sent through reorderPolicy (whose input is
// sections-only); each root rule is positioned with moveRule LAST_IN_POLICY in
// index_in_section order.
func TestMoveWanRulesAndSections_sectionlessPolicyUsesPerRuleMoves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const accountID = "account-456"

	api := mocks.NewWanFirewallBulkPolicyClient(t)
	res := &wanRulesIndexResource{client: &catoclient.Service{AccountId: accountID}, wanBulk: api}

	var sections cato_go_sdk.WanSectionsIndexPolicy
	require.NoError(t, json.Unmarshal(
		[]byte(`{"policy":{"wanFirewall":{"policy":{"sections":[]}}}}`), &sections))
	var rules cato_go_sdk.WanRulesIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"policy":{"rules":[
		{"rule":{"id":"w1","name":"default rule","index":1,"enabled":true,"section":{"id":"","name":""}}},
		{"rule":{"id":"w2","name":"Branch to DC","index":2,"enabled":true,"section":{"id":"","name":""}}}
	]}}}}`), &rules))
	var moved cato_go_sdk.PolicyWanFirewallMoveRule
	require.NoError(t, json.Unmarshal(
		[]byte(`{"policy":{"wanFirewall":{"moveRule":{"status":"SUCCESS"}}}}`), &moved))

	// Initial snapshot + one reorder-loop snapshot. No ReorderPolicy
	// expectation: any reorder call fails the test.
	api.EXPECT().PolicyWanFirewallSectionsIndex(mock.Anything, accountID).Return(&sections, nil).Times(2)
	api.EXPECT().PolicyWanFirewallRulesIndex(mock.Anything, accountID).Return(&rules, nil).Once()

	var movedIDs []string
	api.EXPECT().PolicyWanFirewallMoveRule(mock.Anything, mock.Anything, accountID).
		Run(func(_ context.Context, in cato_models.PolicyMoveRuleInput, _ string, _ ...clientv2.RequestInterceptor) {
			movedIDs = append(movedIDs, in.ID)
			require.NotNil(t, in.To)
			require.NotNil(t, in.To.Position)
			require.Equal(t, cato_models.PolicyRulePositionEnumLastInPolicy, *in.To.Position)
			require.Nil(t, in.To.Ref)
		}).
		Return(&moved, nil).Times(2)
	api.EXPECT().PolicyWanFirewallPublishPolicyRevision(mock.Anything, mock.Anything, accountID).
		Return(nil, nil).Once()

	ruleData, diags := types.MapValueFrom(ctx, WanRuleIndexResourceObjectTypes, map[string]WanRulesRuleItemIndex{
		"default rule": {
			RuleName: types.StringValue("default rule"), SectionName: types.StringValue(""),
			IndexInSection: types.Int64Value(1),
		},
		"Branch to DC": {
			RuleName: types.StringValue("Branch to DC"), SectionName: types.StringValue(""),
			IndexInSection: types.Int64Value(2),
		},
	})
	require.False(t, diags.HasError(), "%v", diags)
	plan := WanRulesIndex{
		RuleData:    ruleData,
		SectionData: types.MapNull(WanSectionIndexResourceObjectTypes),
	}

	_, ruleObjects, outDiags, err := res.moveWanRulesAndSections(ctx, plan)
	require.NoError(t, err)
	require.False(t, outDiags.HasError(), "%v", outDiags)

	// Root rules moved individually, in index_in_section order.
	require.Equal(t, []string{"w1", "w2"}, movedIDs)

	// section_name "" round-trips into state.
	var stateRule WanRulesRuleItemIndex
	obj := ruleObjects.Elements()["default rule"].(types.Object)
	asDiags := obj.As(ctx, &stateRule, basetypes.ObjectAsOptions{})
	require.False(t, asDiags.HasError(), "%v", asDiags)
	require.Equal(t, "", stateRule.SectionName.ValueString())
	require.Equal(t, "w1", stateRule.ID.ValueString())
}

func TestMoveWanRulesAndSectionsRejectsSystemRootRule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api := mocks.NewWanFirewallBulkPolicyClient(t)
	res := &wanRulesIndexResource{client: &catoclient.Service{AccountId: "account-123"}, wanBulk: api}
	var sections cato_go_sdk.WanSectionsIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"policy":{"sections":[]}}}}`), &sections))
	var rules cato_go_sdk.WanRulesIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"wanFirewall":{"policy":{"rules":[{"rule":{"id":"system-1","name":"System rule","index":1,"enabled":true,"section":{"id":"","name":""}},"properties":["SYSTEM"]}]}}}}`), &rules))
	api.EXPECT().PolicyWanFirewallSectionsIndex(mock.Anything, "account-123").Return(&sections, nil).Times(2)
	api.EXPECT().PolicyWanFirewallRulesIndex(mock.Anything, "account-123").Return(&rules, nil).Once()
	ruleData, diags := types.MapValueFrom(ctx, WanRuleIndexResourceObjectTypes, map[string]WanRulesRuleItemIndex{
		"System rule": {RuleName: types.StringValue("System rule"), SectionName: types.StringValue(""), IndexInSection: types.Int64Value(1)},
	})
	require.False(t, diags.HasError(), "%v", diags)
	_, _, outDiags, err := res.moveWanRulesAndSections(ctx, WanRulesIndex{RuleData: ruleData, SectionData: types.MapNull(WanSectionIndexResourceObjectTypes)})
	require.ErrorContains(t, err, "system rule")
	require.True(t, outDiags.HasError())
}
