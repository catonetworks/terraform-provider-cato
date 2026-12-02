package ifpolicy

import (
	"context"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
)

// ResourceClient contains only the SDK operations used by this resource.
type ResourceClient interface {
	InternetFirewallPolicy(
		ctx context.Context,
		accountID string,
		revisionType cato_models.PolicyRevisionType,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.InternetFirewallPolicy, error)
	PolicyInternetFirewallUpdatePolicy(
		ctx context.Context,
		input cato_models.InternetFirewallPolicyUpdateInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyInternetFirewallUpdatePolicy, error)
}

func (r *internetFirewallPolicyResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return &sdkClient{resource: r}
}

// sdkClient forwards operations to the configured SDK client.
type sdkClient struct {
	resource *internetFirewallPolicyResource
}

var _ ResourceClient = (*sdkClient)(nil)

func (c *sdkClient) InternetFirewallPolicy(
	ctx context.Context,
	accountID string,
	revisionType cato_models.PolicyRevisionType,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.InternetFirewallPolicy, error) {
	input := &cato_models.InternetFirewallPolicyInput{
		Revision: &cato_models.PolicyRevisionInput{Type: &revisionType},
	}
	return c.resource.client.Catov2.InternetFirewallPolicy(ctx, accountID, input, interceptors...)
}

func (c *sdkClient) PolicyInternetFirewallUpdatePolicy(
	ctx context.Context,
	input cato_models.InternetFirewallPolicyUpdateInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyInternetFirewallUpdatePolicy, error) {
	return c.resource.client.Catov2.PolicyInternetFirewallUpdatePolicy(ctx, nil, input, accountID, interceptors...)
}
