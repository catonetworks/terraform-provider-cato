package acrule

import (
	"context"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

const acApplicationSchemaType = "ApplicationControlApplication"

// ResourceClient contains only the SDK operations used by this resource.
type ResourceClient interface {
	categorygroup.Client
	ApplicationControlPolicy(
		ctx context.Context,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.ApplicationControlPolicy, error)
	PolicyApplicationControlAddRule(
		ctx context.Context,
		input cato_models.ApplicationControlAddRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyApplicationControlAddRule, error)
	PolicyApplicationControlMoveRule(
		ctx context.Context,
		input cato_models.PolicyMoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyApplicationControlMoveRule, error)
	PolicyApplicationControlRemoveRule(
		ctx context.Context,
		input cato_models.ApplicationControlRemoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyApplicationControlRemoveRule, error)
	PolicyApplicationControlUpdateRule(
		ctx context.Context,
		input cato_models.ApplicationControlUpdateRuleInput,
		accountID string,
		clears categorygroup.ReferenceClear,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyApplicationControlUpdateRule, error)
	PolicyApplicationControlPublishPolicyRevision(
		ctx context.Context,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyApplicationControlPublishPolicyRevision, error)
}

func (c *sdkClient) GroupsCustomCategoryToGroupsMapping(
	ctx context.Context, accountID string, paging cato_models.PagingInput, interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.GroupsCustomCategoryToGroupsMapping, error) {
	return c.resource.client.Catov2.GroupsCustomCategoryToGroupsMapping(ctx, accountID, paging, interceptors...)
}

func (r *applicationControlRuleResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return &sdkClient{resource: r}
}

func (c *sdkClient) ApplicationControlPolicy(
	ctx context.Context,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.ApplicationControlPolicy, error) {
	api := c.resource.client.Catov2
	body, err := api.ApplicationControlPolicy(ctx, accountID, interceptors...)
	if categorygroup.MatchesSchemaError(err, `Cannot query field "group" on type "ApplicationControlApplication".`) {
		return api.ApplicationControlPolicy(ctx, accountID, append(interceptors, categorygroup.LegacyApplicationQuery())...)
	}
	return body, err
}

func (c *sdkClient) PolicyApplicationControlAddRule(
	ctx context.Context,
	input cato_models.ApplicationControlAddRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyApplicationControlAddRule, error) {
	return c.resource.client.Catov2.PolicyApplicationControlAddRule(ctx, input, accountID,
		append(interceptors, categorygroup.LegacyApplicationQuery())...)
}

func (c *sdkClient) PolicyApplicationControlMoveRule(
	ctx context.Context,
	input cato_models.PolicyMoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyApplicationControlMoveRule, error) {
	return c.resource.client.Catov2.PolicyApplicationControlMoveRule(ctx, input, accountID,
		append(interceptors, categorygroup.LegacyApplicationQuery())...)
}

func (c *sdkClient) PolicyApplicationControlRemoveRule(
	ctx context.Context,
	input cato_models.ApplicationControlRemoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyApplicationControlRemoveRule, error) {
	return c.resource.client.Catov2.PolicyApplicationControlRemoveRule(ctx, input, accountID,
		append(interceptors, categorygroup.LegacyApplicationQuery())...)
}

func (c *sdkClient) PolicyApplicationControlUpdateRule(
	ctx context.Context,
	input cato_models.ApplicationControlUpdateRuleInput,
	accountID string,
	clears categorygroup.ReferenceClear,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyApplicationControlUpdateRule, error) {
	interceptors = append(interceptors, applicationControlUpdateWireFields(clears))
	return c.resource.client.Catov2.PolicyApplicationControlUpdateRule(ctx, input, accountID, interceptors...)
}

func applicationControlUpdateWireFields(clears categorygroup.ReferenceClear) clientv2.RequestInterceptor {
	if !clears.Any() {
		return categorygroup.LegacyApplicationQuery()
	}
	return categorygroup.ApplicationWireRequest(func(body map[string]any) {
		variables, _ := body["variables"].(map[string]any)
		input, _ := variables["applicationControlUpdateRuleInput"].(map[string]any)
		rule, _ := input["rule"].(map[string]any)
		for _, name := range []string{"applicationRule", "dataRule", "fileRule"} {
			if typed, ok := rule[name].(map[string]any); ok {
				writeApplicationControlClears(typed, clears)
			}
		}
	})
}

func writeApplicationControlClears(typed map[string]any, clears categorygroup.ReferenceClear) {
	app, _ := typed["application"].(map[string]any)
	if app == nil {
		app = make(map[string]any)
		typed["application"] = app
	}
	if clears.Group {
		app["group"] = nil
	}
	if clears.CustomCategory {
		app["customCategory"] = nil
	}
}

// sdkClient forwards operations to the configured SDK client.
type sdkClient struct {
	resource *applicationControlRuleResource
}

var _ ResourceClient = (*sdkClient)(nil)

func (c *sdkClient) PolicyApplicationControlPublishPolicyRevision(
	ctx context.Context,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyApplicationControlPublishPolicyRevision, error) {
	return c.resource.client.Catov2.PolicyApplicationControlPublishPolicyRevision(ctx, accountID,
		append(interceptors, categorygroup.LegacyApplicationQuery())...)
}
