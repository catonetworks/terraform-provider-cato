package laninterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

func TestClientIdentityTranslationRetry(t *testing.T) {
	t.Parallel()
	nat := "172.16.0.0/24"
	for _, tc := range []struct {
		name, message string
		translation   *string
		wantCalls     int
		wantError     bool
	}{
		{name: "size mismatch retries once", message: "exact same subnet size", wantCalls: 2},
		{name: "unrelated failure is returned", message: "permission denied", wantCalls: 1, wantError: true},
		{name: "explicit NAT is preserved", message: "exact same subnet size", translation: &nat, wantCalls: 1, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				defer func() { require.NoError(t, req.Body.Close()) }()
				var payload struct {
					Variables map[string]any `json:"variables"`
				}
				require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
				calls++
				in := payload.Variables["updateSocketInterfaceInput"].(map[string]any)
				in = in["lan"].(map[string]any)
				w.Header().Set("Content-Type", "application/json")
				if calls == 1 {
					if tc.translation == nil {
						require.NotContains(t, in, "translatedSubnet")
					} else {
						require.Equal(t, *tc.translation, in["translatedSubnet"])
					}
					require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"message": tc.message}}}))
					return
				}
				require.Equal(t, "10.20.0.0/24", in["translatedSubnet"])
				require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{}}))
			}))
			defer server.Close()
			sdk, err := cato_go_sdk.New(server.URL, "test-token", "account-123", server.Client(), nil)
			require.NoError(t, err)
			res := &lanInterfaceResource{client: &catoclient.Service{Catov2: catoclient.NewProviderSDKClient(sdk)}}
			input := cato_models.UpdateSocketInterfaceInput{Lan: &cato_models.SocketInterfaceLanInput{Subnet: "10.20.0.0/24", TranslatedSubnet: tc.translation}}
			_, err = res.resourceAPI().SiteUpdateSocketInterface(context.Background(), "site-1", cato_models.SocketInterfaceIDEnum("INT_1"), input, "account-123")
			if tc.wantError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Nil(t, input.Lan.TranslatedSubnet)
			}
			require.Equal(t, tc.wantCalls, calls)
		})
	}
}
