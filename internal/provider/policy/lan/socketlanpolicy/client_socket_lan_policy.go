package socketlanpolicy

import (
	"context"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
)

// ResourceClient contains only the SDK operations used by this resource.
type ResourceClient interface {
	PolicySocketLanPolicy(
		ctx context.Context,
		accountID string,
		revisionType cato_models.PolicyRevisionType,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicySocketLanPolicy, error)
	PolicySocketLanUpdatePolicy(
		ctx context.Context,
		input cato_models.SocketLanPolicyUpdateInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicySocketLanUpdatePolicy, error)
}

func (r *socketLanPolicyResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return &sdkClient{resource: r}
}

// sdkClient forwards operations to the configured SDK client.
type sdkClient struct {
	resource *socketLanPolicyResource
}

var _ ResourceClient = (*sdkClient)(nil)

func (c *sdkClient) PolicySocketLanPolicy(
	ctx context.Context,
	accountID string,
	revisionType cato_models.PolicyRevisionType,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicySocketLanPolicy, error) {
	input := &cato_models.SocketLanPolicyInput{
		Revision: &cato_models.PolicyRevisionInput{Type: &revisionType},
	}
	return c.resource.client.Catov2.PolicySocketLanPolicy(ctx, accountID, input, interceptors...)
}

func (c *sdkClient) PolicySocketLanUpdatePolicy(
	ctx context.Context,
	input cato_models.SocketLanPolicyUpdateInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicySocketLanUpdatePolicy, error) {
	return c.resource.client.Catov2.PolicySocketLanUpdatePolicy(ctx, nil, input, accountID, interceptors...)
}
