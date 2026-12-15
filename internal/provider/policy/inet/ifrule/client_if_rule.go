package ifrule

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

type InternetFirewallPolicyClient interface {
	GroupsCustomCategoryToGroupsMapping(
		ctx context.Context,
		accountID string,
		pagingInput cato_models.PagingInput,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.GroupsCustomCategoryToGroupsMapping, error)
	PolicyInternetFirewallDestinationGroups(ctx context.Context, accountID, ruleID string) (*cato_models.InternetFirewallRule, error)

	PolicyInternetFirewallAddRule(
		ctx context.Context,
		internetFirewallAddRuleInput cato_models.InternetFirewallAddRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyInternetFirewallAddRule, error)
	PolicyInternetFirewallPublishPolicyRevision(
		ctx context.Context,
		internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
		policyPublishRevisionInput *cato_models.PolicyPublishRevisionInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyInternetFirewallPublishPolicyRevision, error)
	PolicyInternetFirewall(
		ctx context.Context,
		internetFirewallPolicyInput *cato_models.InternetFirewallPolicyInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.Policy, error)
	PolicyInternetFirewallMoveRule(
		ctx context.Context,
		internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
		policyMoveRuleInput cato_models.PolicyMoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyInternetFirewallMoveRule, error)
	PolicyInternetFirewallUpdateRule(
		ctx context.Context,
		internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
		internetFirewallUpdateRuleInput cato_models.InternetFirewallUpdateRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyInternetFirewallUpdateRule, error)
	PolicyInternetFirewallRemoveRule(
		ctx context.Context,
		internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
		internetFirewallRemoveRuleInput cato_models.InternetFirewallRemoveRuleInput,
		accountID string,
		interceptors ...clientv2.RequestInterceptor,
	) (*cato_go_sdk.PolicyInternetFirewallRemoveRule, error)
}

// ResourceClient contains only the SDK operations used by this resource.
type ResourceClient = InternetFirewallPolicyClient

func (r *InternetFwRuleResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	if r.IfwClient != nil {
		return r.IfwClient
	}
	return &sdkClient{resource: r}
}

func (c *sdkClient) PolicyInternetFirewall(
	ctx context.Context,
	internetFirewallPolicyInput *cato_models.InternetFirewallPolicyInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.Policy, error) {
	return c.resource.Client.Catov2.PolicyInternetFirewall(ctx, internetFirewallPolicyInput, accountID, interceptors...)
}

func (c *sdkClient) PolicyInternetFirewallAddRule(
	ctx context.Context,
	internetFirewallAddRuleInput cato_models.InternetFirewallAddRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyInternetFirewallAddRule, error) {
	interceptors = append(interceptors, destinationGroupWireFields("internetFirewallAddRuleInput", false, true, nil))
	return c.resource.Client.Catov2.PolicyInternetFirewallAddRule(ctx, internetFirewallAddRuleInput, accountID, interceptors...)
}

func (c *sdkClient) PolicyInternetFirewallMoveRule(
	ctx context.Context,
	internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
	policyMoveRuleInput cato_models.PolicyMoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyInternetFirewallMoveRule, error) {
	return c.resource.Client.Catov2.PolicyInternetFirewallMoveRule(
		ctx,
		internetFirewallPolicyMutationInput,
		policyMoveRuleInput,
		accountID,
		interceptors...,
	)
}

func (c *sdkClient) PolicyInternetFirewallPublishPolicyRevision(
	ctx context.Context,
	internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
	policyPublishRevisionInput *cato_models.PolicyPublishRevisionInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyInternetFirewallPublishPolicyRevision, error) {
	return c.resource.Client.Catov2.PolicyInternetFirewallPublishPolicyRevision(
		ctx,
		internetFirewallPolicyMutationInput,
		policyPublishRevisionInput,
		accountID,
		interceptors...,
	)
}

func (c *sdkClient) PolicyInternetFirewallRemoveRule(
	ctx context.Context,
	internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
	internetFirewallRemoveRuleInput cato_models.InternetFirewallRemoveRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyInternetFirewallRemoveRule, error) {
	return c.resource.Client.Catov2.PolicyInternetFirewallRemoveRule(
		ctx,
		internetFirewallPolicyMutationInput,
		internetFirewallRemoveRuleInput,
		accountID,
		interceptors...,
	)
}

func (c *sdkClient) PolicyInternetFirewallUpdateRule(
	ctx context.Context,
	internetFirewallPolicyMutationInput *cato_models.InternetFirewallPolicyMutationInput,
	internetFirewallUpdateRuleInput cato_models.InternetFirewallUpdateRuleInput,
	accountID string,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.PolicyInternetFirewallUpdateRule, error) {
	rule := internetFirewallUpdateRuleInput.Rule
	keepEmptyGroup := rule != nil && rule.Destination != nil && rule.Destination.Group != nil
	clearExceptions := make(map[int]bool)
	if rule != nil {
		for i, exception := range rule.Exceptions {
			if exception != nil && exception.Destination != nil && categorygroup.IsGroupClear(exception.Destination.Group) {
				clearExceptions[i] = true
			}
		}
	}
	interceptors = append(interceptors, destinationGroupWireFields(
		"internetFirewallUpdateRuleInput", keepEmptyGroup, false, clearExceptions,
	))
	return c.resource.Client.Catov2.PolicyInternetFirewallUpdateRule(
		ctx,
		internetFirewallPolicyMutationInput,
		internetFirewallUpdateRuleInput,
		accountID,
		interceptors...,
	)
}

// sdkClient forwards operations to the configured SDK client.
type sdkClient struct{ resource *InternetFwRuleResource }

var _ ResourceClient = (*sdkClient)(nil)

func (c *sdkClient) GroupsCustomCategoryToGroupsMapping(
	ctx context.Context,
	accountID string,
	pagingInput cato_models.PagingInput,
	interceptors ...clientv2.RequestInterceptor,
) (*cato_go_sdk.GroupsCustomCategoryToGroupsMapping, error) {
	return c.resource.Client.Catov2.GroupsCustomCategoryToGroupsMapping(ctx, accountID, pagingInput, interceptors...)
}

// The pinned SDK's standard policy query omits destination groups.
const destinationGroupsDocument = `query internetFirewallDestinationGroups($accountId: ID!) {
	policy(accountId: $accountId) {
		internetFirewall {
			policy {
				rules {
					rule {
						id
						destination { group { id name } }
						exceptions { name destination { group { id name } } }
					}
				}
			}
		}
	}
}`

func (c *sdkClient) PolicyInternetFirewallDestinationGroups(
	ctx context.Context, accountID, ruleID string,
) (*cato_models.InternetFirewallRule, error) {
	var result struct {
		Policy struct {
			InternetFirewall struct {
				Policy struct {
					Rules []struct {
						Rule cato_models.InternetFirewallRule `json:"rule"`
					} `json:"rules"`
				} `json:"policy"`
			} `json:"internetFirewall"`
		} `json:"policy"`
	}
	err := c.resource.Client.V2().Client.Post(
		ctx, "internetFirewallDestinationGroups", destinationGroupsDocument, &result, map[string]any{"accountId": accountID},
	)
	if err != nil {
		return nil, err
	}
	for i := range result.Policy.InternetFirewall.Policy.Rules {
		rule := &result.Policy.InternetFirewall.Policy.Rules[i].Rule
		if rule.ID == ruleID {
			return rule, nil
		}
	}
	return nil, nil
}

// The generated create input serializes an unset group even on older accounts.
// Omit it unless the plan sends groups or explicitly clears them on update.
func destinationGroupWireFields(
	variable string, keepEmptyGroup, fullDestination bool, clearExceptions map[int]bool,
) clientv2.RequestInterceptor {
	return func(ctx context.Context, req *http.Request, info *clientv2.GQLRequestInfo, res any, next clientv2.RequestInterceptorFunc) error {
		var body map[string]any
		decoder := json.NewDecoder(req.Body)
		decoder.UseNumber()
		err := decoder.Decode(&body)
		_ = req.Body.Close()
		if err != nil {
			return err
		}

		vars, _ := body["variables"].(map[string]any)
		input, _ := vars[variable].(map[string]any)
		rule, _ := input["rule"].(map[string]any)
		rewriteDestinationGroupFields(rule, keepEmptyGroup, fullDestination)
		exceptions, _ := rule["exceptions"].([]any)
		for i, item := range exceptions {
			exception, _ := item.(map[string]any)
			rewriteDestinationGroupFields(exception, clearExceptions[i], true)
		}

		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		req.Body = io.NopCloser(bytes.NewReader(raw))
		req.ContentLength = int64(len(raw))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(raw)), nil
		}
		return next(ctx, req, info, res)
	}
}

func rewriteDestinationGroupFields(rule map[string]any, keepEmptyGroup, fullDestination bool) {
	destination, _ := rule["destination"].(map[string]any)
	groups, _ := destination["group"].([]any)
	switch {
	case len(groups) == 0 && !keepEmptyGroup:
		delete(destination, "group")
	case len(groups) > 0 && fullDestination:
		delete(destination, "customCategory")
	}
}
