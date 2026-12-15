package wnwrule

import (
	"context"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

// ResourceClient contains only the SDK operations used by this resource.
type ResourceClient interface {
	categorygroup.Client
	PolicyWanNetworkAddRule(
		ctx context.Context,
		input cato_models.WanNetworkAddRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanNetworkAddRule, error)
	PolicyWanNetworkPublishPolicyRevision(
		ctx context.Context,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanNetworkPublishPolicyRevision, error)
	PolicyWanNetworkRemoveRule(
		ctx context.Context,
		input cato_models.WanNetworkRemoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanNetworkRemoveRule, error)
	PolicyWanNetworkUpdateRule(
		ctx context.Context,
		input cato_models.WanNetworkUpdateRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyWanNetworkUpdateRule, error)
	WanNetworkPolicy(ctx context.Context, accountID string, interceptors ...clientv2.RequestInterceptor) (*cato_go_sdk.WanNetworkPolicy, error)
}

func (r *wanNetworkRuleResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return &sdkClient{resource: r}
}

func (c *sdkClient) PolicyWanNetworkAddRule(
	ctx context.Context,
	input cato_models.WanNetworkAddRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanNetworkAddRule, error) {
	interceptors = append(interceptors, categorygroup.ApplicationWireFields("wanNetworkAddRuleInput", false, false, nil))
	return c.resource.client.Catov2.PolicyWanNetworkAddRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanNetworkPublishPolicyRevision(
	ctx context.Context,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanNetworkPublishPolicyRevision, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyWanNetworkPublishPolicyRevision(ctx, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanNetworkRemoveRule(
	ctx context.Context,
	input cato_models.WanNetworkRemoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanNetworkRemoveRule, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyWanNetworkRemoveRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyWanNetworkUpdateRule(
	ctx context.Context,
	input cato_models.WanNetworkUpdateRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyWanNetworkUpdateRule, error) {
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
	interceptors = append(interceptors, categorygroup.ApplicationWireFields("wanNetworkUpdateRuleInput", true, clearGroup, clearExceptions))
	return c.resource.client.Catov2.PolicyWanNetworkUpdateRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) WanNetworkPolicy(
	ctx context.Context,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.WanNetworkPolicy, error) {
	response, err := c.resource.client.Catov2.WanNetworkPolicy(ctx, accountID, interceptors...)
	if categorygroup.MatchesSchemaError(err, `Cannot query field "group" on type "WanNetworkRuleApplication".`) {
		interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
		return c.resource.client.Catov2.WanNetworkPolicy(ctx, accountID, interceptors...)
	}
	return response, err
}

// sdkClient forwards operations to the configured SDK client.
type sdkClient struct{ resource *wanNetworkRuleResource }

var _ ResourceClient = (*sdkClient)(nil)

func (c *sdkClient) GroupsCustomCategoryToGroupsMapping(
	ctx context.Context,
	accountID string,
	paging cato_models.PagingInput,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.GroupsCustomCategoryToGroupsMapping, error) {
	return c.resource.client.Catov2.GroupsCustomCategoryToGroupsMapping(ctx, accountID, paging, interceptors...)
}
