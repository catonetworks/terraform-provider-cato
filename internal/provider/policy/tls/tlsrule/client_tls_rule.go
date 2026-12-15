package tlsrule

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
	PolicyTLSInspectAddRule(
		ctx context.Context,
		input cato_models.TLSInspectAddRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyTLSInspectAddRule, error)
	PolicyTLSInspectMoveRule(
		ctx context.Context,
		input cato_models.PolicyMoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyTLSInspectMoveRule, error)
	PolicyTLSInspectPublishPolicyRevision(
		ctx context.Context,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyTLSInspectPublishPolicyRevision, error)
	PolicyTLSInspectRemoveRule(
		ctx context.Context,
		input cato_models.TLSInspectRemoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyTLSInspectRemoveRule, error)
	PolicyTLSInspectUpdateRule(
		ctx context.Context,
		input cato_models.TLSInspectUpdateRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyTLSInspectUpdateRule, error)
	Tlsinspectpolicy(ctx context.Context, accountID string, interceptors ...clientv2.RequestInterceptor) (*cato_go_sdk.Tlsinspectpolicy, error)
}

func (r *tlsInspectionRuleResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return &sdkClient{resource: r}
}

func (c *sdkClient) PolicyTLSInspectAddRule(
	ctx context.Context,
	input cato_models.TLSInspectAddRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyTLSInspectAddRule, error) {
	interceptors = append(interceptors, categorygroup.ApplicationWireFields("tlsInspectAddRuleInput", false, false, nil))
	return c.resource.client.Catov2.PolicyTLSInspectAddRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyTLSInspectMoveRule(
	ctx context.Context,
	input cato_models.PolicyMoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyTLSInspectMoveRule, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyTLSInspectMoveRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyTLSInspectPublishPolicyRevision(
	ctx context.Context,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyTLSInspectPublishPolicyRevision, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyTLSInspectPublishPolicyRevision(ctx, accountID, interceptors...)
}

func (c *sdkClient) PolicyTLSInspectRemoveRule(
	ctx context.Context,
	input cato_models.TLSInspectRemoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyTLSInspectRemoveRule, error) {
	interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
	return c.resource.client.Catov2.PolicyTLSInspectRemoveRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) PolicyTLSInspectUpdateRule(
	ctx context.Context,
	input cato_models.TLSInspectUpdateRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyTLSInspectUpdateRule, error) {
	clearGroup := input.Rule != nil && input.Rule.Application != nil && len(input.Rule.Application.Group) == 0 &&
		input.Rule.Application.Group != nil
	interceptors = append(interceptors, categorygroup.ApplicationWireFields("tlsInspectUpdateRuleInput", true, clearGroup, nil))
	return c.resource.client.Catov2.PolicyTLSInspectUpdateRule(ctx, input, accountID, interceptors...)
}

func (c *sdkClient) Tlsinspectpolicy(
	ctx context.Context,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.Tlsinspectpolicy, error) {
	response, err := c.resource.client.Catov2.Tlsinspectpolicy(ctx, accountID, interceptors...)
	if categorygroup.MatchesSchemaError(err, `Cannot query field "group" on type "TlsInspectApplication".`) {
		interceptors = append(interceptors, categorygroup.LegacyApplicationQuery())
		return c.resource.client.Catov2.Tlsinspectpolicy(ctx, accountID, interceptors...)
	}
	return response, err
}

// sdkClient forwards operations to the configured SDK client.
type sdkClient struct{ resource *tlsInspectionRuleResource }

var _ ResourceClient = (*sdkClient)(nil)

func (c *sdkClient) GroupsCustomCategoryToGroupsMapping(
	ctx context.Context,
	accountID string,
	paging cato_models.PagingInput,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.GroupsCustomCategoryToGroupsMapping, error) {
	return c.resource.client.Catov2.GroupsCustomCategoryToGroupsMapping(ctx, accountID, paging, interceptors...)
}
