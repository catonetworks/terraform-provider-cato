package ifindex

import (
	"context"
	"encoding/json"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/mocks"
)

func TestSDKIndexesExcludeSubPolicyElements(t *testing.T) {
	t.Parallel()
	api := mocks.NewInternetFirewallBulkPolicyClient(t)
	client := &sdkClient{resource: &ifwRulesIndexResource{ifwBulk: api}}
	var sections cato.IfwSectionsIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"internetFirewall":{"policy":{"sections":[{"section":{"id":"main-empty","name":"Main empty"}},{"section":{"id":"child-empty","name":"Child empty","subPolicyId":"sub-1"}},{"section":{"id":"main","name":"Main","subPolicyId":""}}]}}}}`), &sections))
	var rules cato.IfwRulesIndexPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"policy":{"internetFirewall":{"policy":{"rules":[{"rule":{"id":"main-rule","section":{"id":"main"}}},{"rule":{"id":"child-rule","section":{"id":"child","subPolicyId":"sub-1"}}},{"rule":{"id":"orphan-rule"}}]}}}}`), &rules))
	api.EXPECT().PolicyInternetFirewallSectionsIndex(mock.Anything, "123").Return(&sections, nil).Once()
	api.EXPECT().PolicyInternetFirewallRulesIndex(mock.Anything, "123").Return(&rules, nil).Once()
	actualSections, err := client.PolicyInternetFirewallSectionsIndex(context.Background(), "123")
	require.NoError(t, err)
	rows := actualSections.Policy.InternetFirewall.Policy.Sections
	require.Len(t, rows, 2)
	require.Equal(t, "main-empty", rows[0].Section.ID)
	require.Equal(t, "main", rows[1].Section.ID)
	actualRules, err := client.PolicyInternetFirewallRulesIndex(context.Background(), "123")
	require.NoError(t, err)
	ruleRows := actualRules.Policy.InternetFirewall.Policy.Rules
	require.Len(t, ruleRows, 2)
	require.Equal(t, "main-rule", ruleRows[0].Rule.ID)
	require.Equal(t, "orphan-rule", ruleRows[1].Rule.ID)
}
