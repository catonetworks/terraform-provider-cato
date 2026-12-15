package wfrule

import (
	"context"
	"fmt"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

// ResourceClient contains only the SDK operations used by this resource.
type ResourceClient interface {
	categorygroup.Client
	PolicyWanFirewallApplicationGroups(context.Context, string, string) (*categorygroup.RuleGroups, error)
	PolicyWanFirewall(
		ctx context.Context,
		wanFirewallPolicyInput *cato_models.WanFirewallPolicyInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.Policy, error)
	PolicyWanFirewallAddRule(
		ctx context.Context,
		input cato_models.WanFirewallAddRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanFirewallAddRule, error)
	PolicyWanFirewallMoveRule(
		ctx context.Context,
		input cato_models.PolicyMoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanFirewallMoveRule, error)
	PolicyWanFirewallPublishPolicyRevision(
		ctx context.Context,
		input *cato_models.PolicyPublishRevisionInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanFirewallPublishPolicyRevision, error)
	PolicyWanFirewallRemoveRule(
		ctx context.Context,
		input cato_models.WanFirewallRemoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanFirewallRemoveRule, error)
	PolicyWanFirewallUpdateRule(
		ctx context.Context,
		input cato_models.WanFirewallUpdateRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanFirewallUpdateRule, error)
}

func (r *WanFwRuleResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return &sdkClient{resource: r}
}

func (c *sdkClient) PolicyWanFirewall(
	ctx context.Context,
	wanFirewallPolicyInput *cato_models.WanFirewallPolicyInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.Policy, error) {
	return c.resource.client.Catov2.PolicyWanFirewall(ctx, wanFirewallPolicyInput, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanFirewallAddRule(
	ctx context.Context,
	input cato_models.WanFirewallAddRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanFirewallAddRule, error) {
	interceptors = append(interceptors, categorygroup.ApplicationWireFields("wanFirewallAddRuleInput", false, false, nil))
	return c.resource.client.Catov2.PolicyWanFirewallAddRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanFirewallMoveRule(
	ctx context.Context,
	input cato_models.PolicyMoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanFirewallMoveRule, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyWanFirewallMoveRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanFirewallPublishPolicyRevision(
	ctx context.Context,
	input *cato_models.PolicyPublishRevisionInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanFirewallPublishPolicyRevision, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyWanFirewallPublishPolicyRevision(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanFirewallRemoveRule(
	ctx context.Context,
	input cato_models.WanFirewallRemoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanFirewallRemoveRule, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyWanFirewallRemoveRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanFirewallUpdateRule(
	ctx context.Context,
	input cato_models.WanFirewallUpdateRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanFirewallUpdateRule, error) {
	rule := input.Rule
	clearGroup := rule != nil && rule.Application != nil && categorygroup.IsGroupClear(rule.Application.Group)
	clearExceptions := make(map[int]bool)
	if rule != nil {
		for i, exception := range rule.Exceptions {
			if exception != nil && exception.Application != nil && categorygroup.IsGroupClear(exception.Application.Group) {
				clearExceptions[i] = true
			}
		}
	}
	interceptors = append(interceptors, categorygroup.ApplicationWireFields("wanFirewallUpdateRuleInput", true, clearGroup, clearExceptions))
	return c.resource.client.Catov2.PolicyWanFirewallUpdateRule(ctx, input, accountID, interceptors...)
}

// sdkClient forwards operations to the configured SDK client.
type sdkClient struct{ resource *WanFwRuleResource }

var _ ResourceClient = (*sdkClient)(nil)

func (c *sdkClient) GroupsCustomCategoryToGroupsMapping(
	ctx context.Context,
	accountID string,
	paging cato_models.PagingInput,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.GroupsCustomCategoryToGroupsMapping, error) {
	return c.resource.client.Catov2.GroupsCustomCategoryToGroupsMapping(ctx, accountID, paging, interceptors...)
}

// The standard WAN Firewall policy projection omits groups in application blocks.
const wanFirewallApplicationGroupsDocument = `query wanFirewallApplicationGroups($accountId: ID!) {
	policy(accountId: $accountId) {
		wanFirewall {
			policy {
				rules {
					rule {
						id
						application { group { id name } }
						exceptions { name application { group { id name } } }
					}
				}
			}
		}
	}
}`

func (c *sdkClient) PolicyWanFirewallApplicationGroups(
	ctx context.Context, accountID, ruleID string,
) (*categorygroup.RuleGroups, error) {
	var result struct {
		Policy struct {
			WanFirewall struct {
				Policy struct {
					Rules []struct {
						Rule cato_models.WanFirewallRule `json:"rule"`
					} `json:"rules"`
				} `json:"policy"`
			} `json:"wanFirewall"`
		} `json:"policy"`
	}
	err := c.resource.client.V2().Client.Post(
		ctx, "wanFirewallApplicationGroups", wanFirewallApplicationGroupsDocument, &result, map[string]any{"accountId": accountID},
	)
	if categorygroup.MatchesSchemaError(err, `Cannot query field "group" on type "WanFirewallApplication".`) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range result.Policy.WanFirewall.Policy.Rules {
		if entry.Rule.ID != ruleID {
			continue
		}
		groups := &categorygroup.RuleGroups{Exceptions: make(map[string][]*cato_models.GroupRef)}
		if entry.Rule.Application != nil {
			groups.Application = entry.Rule.Application.Group
		}
		for _, exception := range entry.Rule.Exceptions {
			if exception != nil && exception.Application != nil {
				groups.Exceptions[exception.Name] = exception.Application.Group
			}
		}
		return groups, nil
	}
	return nil, fmt.Errorf("rule %q is missing from the WAN Firewall policy", ruleID)
}
