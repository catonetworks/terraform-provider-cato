package ifrule

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

func TestDestinationGroupsSDKProjection(t *testing.T) {
	t.Parallel()
	sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
		var body struct {
			Query     string            `json:"query"`
			Variables map[string]string `json:"variables"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(t, "account-123", body.Variables["accountId"])
		require.Contains(t, body.Query, "destination { group { id name } }")
		return `{"data":{"policy":{"internetFirewall":{"policy":{"rules":[
			{"rule":{"id":"other-rule","destination":{"group":[]},"exceptions":[]}},
			{"rule":{"id":"rule-123","destination":{"group":[{"id":"group-1","name":"Training"}]},
				"exceptions":[{"name":"Support","destination":{"group":[{"id":"group-2","name":"Support"}]}}]}}
		]}}}}}`
	})
	rule, err := sdk.PolicyInternetFirewallDestinationGroups(t.Context(), "account-123", "rule-123")
	require.NoError(t, err)
	require.Equal(t, []*cato_models.GroupRef{{ID: "group-1", Name: "Training"}}, rule.Destination.Group)
	require.Equal(t, "Support", rule.Exceptions[0].Name)
	require.Equal(t, []*cato_models.GroupRef{{ID: "group-2", Name: "Support"}}, rule.Exceptions[0].Destination.Group)
}

func TestDestinationGroupsSDKMutationFields(t *testing.T) {
	t.Parallel()
	legacy := []*cato_models.CustomCategoryRefInput{{By: cato_models.ObjectRefByID, Input: "cc-1"}}
	groups := []*cato_models.GroupRefInput{{By: cato_models.ObjectRefByID, Input: "group-2"}}
	exceptions := []*cato_models.InternetFirewallRuleExceptionInput{
		{Name: "Support", Destination: &cato_models.InternetFirewallDestinationInput{Group: groups}},
	}
	t.Run("create", func(t *testing.T) {
		t.Parallel()
		sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
			root, exception := destinationMutationFields(t, req, "internetFirewallAddRuleInput")
			require.NotContains(t, root, "group")
			require.JSONEq(t, `[{"by":"ID","input":"cc-1"}]`, string(root["customCategory"]))
			require.NotContains(t, exception, "customCategory")
			require.JSONEq(t, `[{"by":"ID","input":"group-2"}]`, string(exception["group"]))
			return `{"data":{}}`
		})
		_, err := sdk.PolicyInternetFirewallAddRule(t.Context(), cato_models.InternetFirewallAddRuleInput{
			Rule: &cato_models.InternetFirewallAddRuleDataInput{
				Destination: &cato_models.InternetFirewallDestinationInput{CustomCategory: legacy},
				Exceptions:  exceptions,
			},
		}, "account-123")
		require.NoError(t, err)
	})
	t.Run("clear on update", func(t *testing.T) {
		t.Parallel()
		sdk := newDestinationGroupTestClient(t, func(req *http.Request) string {
			root, exception := destinationMutationFields(t, req, "internetFirewallUpdateRuleInput")
			require.JSONEq(t, "[]", string(root["group"]))
			require.NotContains(t, exception, "customCategory")
			require.JSONEq(t, `[{"by":"ID","input":"group-2"}]`, string(exception["group"]))
			return `{"data":{}}`
		})
		_, err := sdk.PolicyInternetFirewallUpdateRule(t.Context(), nil, cato_models.InternetFirewallUpdateRuleInput{
			ID: "rule-123",
			Rule: &cato_models.InternetFirewallUpdateRuleDataInput{
				Destination: &cato_models.InternetFirewallDestinationUpdateInput{Group: []*cato_models.GroupRefInput{}},
				Exceptions:  exceptions,
			},
		}, "account-123")
		require.NoError(t, err)
	})
}

func destinationMutationFields(
	t *testing.T, req *http.Request, variable string,
) (destination, exception map[string]json.RawMessage) {
	t.Helper()
	var body struct {
		Variables map[string]json.RawMessage `json:"variables"`
	}
	var input struct {
		Rule struct {
			Destination map[string]json.RawMessage `json:"destination"`
			Exceptions  []struct {
				Destination map[string]json.RawMessage `json:"destination"`
			} `json:"exceptions"`
		} `json:"rule"`
	}
	require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
	require.NoError(t, json.Unmarshal(body.Variables[variable], &input))
	rule := input.Rule
	require.Len(t, rule.Exceptions, 1)
	return rule.Destination, rule.Exceptions[0].Destination
}

type destinationGroupTestTransport func(*http.Request) (*http.Response, error)

func (f destinationGroupTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newDestinationGroupTestClient(t *testing.T, respond func(*http.Request) string) *sdkClient {
	t.Helper()
	transport := destinationGroupTestTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "account-123", req.Header.Get("x-account-id"))
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(respond(req)))}, nil
	})
	client, err := cato.New("https://cato.example/api", "test-token", "account-123", &http.Client{Transport: transport}, nil)
	require.NoError(t, err)
	return &sdkClient{resource: &InternetFwRuleResource{
		Client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(client), AccountId: "account-123"},
	}}
}
