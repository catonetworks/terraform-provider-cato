package catoclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	m "github.com/catonetworks/cato-go-sdk/models"
	"github.com/stretchr/testify/require"
)

func TestProviderSDKSiteDetailsBeforeBandwidthRollout(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			OperationName string         `json:"operationName"`
			Query         string         `json:"query"`
			Variables     map[string]any `json:"variables"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, "provider-account", r.Header.Get("x-account-id"))
		require.Equal(t, "siteGeneralDetails", request.OperationName)
		require.Equal(t, "provider-account", request.Variables["accountId"])
		require.Equal(t, map[string]any{"by": "ID", "input": "site-1"}, request.Variables["siteRefInput"])
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(request.Query, "siteBandwidthLimit") {
			_, err := w.Write([]byte(`{"errors":[{"message":"Cannot query field siteBandwidthLimit on SiteGeneralDetailsPayload"}]}`))
			require.NoError(t, err)
			return
		}
		_, err := w.Write([]byte(`{"data":{"site":{"siteGeneralDetails":{"site":{"id":"site-1","name":"test site"},"description":"before rollout"}}}}`))
		require.NoError(t, err)
	}))
	defer server.Close()

	client, err := cato.New(server.URL, "test-token", "provider-account", nil, nil)
	require.NoError(t, err)
	service := &Service{Catov2: NewProviderSDKClient(client)}
	// Some resource adapters use V2(), while others call Catov2 directly.
	// Both must be safe without requiring callers to opt into Filtered methods.
	for _, sdk := range []*cato.Client{service.V2(), service.Catov2.Client} {
		result, err := sdk.SiteGeneralDetails(context.Background(), m.SiteRefInput{By: m.ObjectRefByID, Input: "site-1"}, "provider-account")
		require.NoError(t, err)
		details := result.GetSite().GetSiteGeneralDetails()
		require.Equal(t, "site-1", details.GetSite().ID)
		require.Equal(t, "test site", details.GetSite().Name)
		require.Equal(t, "before rollout", *details.Description)
	}
}
