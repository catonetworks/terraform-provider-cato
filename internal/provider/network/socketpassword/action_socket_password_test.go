package socketpassword

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

func TestInvokeSocketPasswordUpdate(t *testing.T) {
	current, replacement := "test-current-"+t.Name(), "test-replacement-"+t.Name()
	t.Setenv(envCurrentWebUI, current)
	t.Setenv(envNewWebUI, replacement)
	dumpDir := t.TempDir()
	t.Setenv("TF_API_DUMP_DIR", dumpDir)

	for _, test := range []struct {
		name       string
		httpStatus int
		body       string
		wantError  string
		by         string
		input      string
	}{
		{name: "updated", httpStatus: 200, body: `{"data":{"networkConfig":{"socketWebUi":{"updatePassword":{"passwordStatus":{"passwordStatus":"CONFIGURED"}}}}}}`},
		{name: "updated by name", by: "NAME", input: "npl2", httpStatus: 200, body: `{"data":{"networkConfig":{"socketWebUi":{"updatePassword":{"passwordStatus":{"passwordStatus":"CONFIGURED"}}}}}}`},
		{name: "ambiguous name", by: "NAME", input: "npl2", httpStatus: 200, body: `{"errors":[{"extensions":{"code":"INVALID_SOCKET_REFERENCE"}}]}`, wantError: "unambiguous Socket ID or exact name"},
		{name: "incorrect password", httpStatus: 200, body: `{"errors":[{"message":"` + current + `","extensions":{"code":"WRONG_CURRENT_PASSWORD"}}]}`, wantError: "the current Socket WebUI password is incorrect"},
		{name: "policy rejected", httpStatus: 200, body: `{"errors":[{"message":"` + replacement + `","extensions":{"code":"PASSWORD_POLICY_REJECTED"}}]}`, wantError: "the new password does not meet the Socket password policy"},
		{name: "unrecognized error", httpStatus: 200, body: `{"errors":[{"message":"` + current + `","extensions":{"code":"` + replacement + `"}}]}`, wantError: uncertainOutcome},
		{name: "access denied", httpStatus: 403, body: current + replacement, wantError: "the Cato API denied access"},
		{name: "missing payload", httpStatus: 200, body: `{"data":{"networkConfig":{"socketWebUi":{"updatePassword":null}}}}`, wantError: uncertainOutcome},
		{name: "gateway failure", httpStatus: 502, body: current + replacement, wantError: uncertainOutcome},
		{name: "redirect", httpStatus: 307, wantError: uncertainOutcome},
	} {
		t.Run(test.name, func(t *testing.T) {
			var id any
			var ref types.Object
			by, input := test.by, test.input
			if by == "" {
				by, input = "ID", "socket-test"
				id, ref = input, types.ObjectNull(socketReferenceTypes)
			} else {
				ref = socketRefValue(types.StringValue(by), types.StringValue(input))
			}
			var requests atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "account-test", r.Header.Get("x-account-id"))
				assert.Equal(t, "api-key-"+t.Name(), r.Header.Get("x-api-key"))
				assert.Equal(t, "cato-terraform-test", r.UserAgent())
				var body struct {
					OperationName string         `json:"operationName"`
					Query         string         `json:"query"`
					Variables     map[string]any `json:"variables"`
				}
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				assert.Equal(t, "SocketWebUiUpdatePassword", body.OperationName)
				assert.Contains(t, body.Query, "networkConfig(accountId: $accountId)")
				assert.Contains(t, body.Query, "updatePassword(input: $input)")
				assert.NotContains(t, body.Query, current)
				assert.NotContains(t, body.Query, replacement)
				assert.Equal(t, map[string]any{
					"accountId": "account-test",
					"input": map[string]any{
						"socket":          map[string]any{"by": by, "input": input},
						"currentPassword": current,
						"newPassword":     replacement,
					},
				}, body.Variables)
				if test.httpStatus == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/redirected")
				}
				w.WriteHeader(test.httpStatus)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()

			update := NewAction("test").(*updatePasswordAction)
			update.httpClient.Transport = server.Client().Transport
			var configured action.ConfigureResponse
			update.Configure(t.Context(), action.ConfigureRequest{ProviderData: &catoclient.Service{
				BaseURL: server.URL, Token: "api-key-" + t.Name(), AccountId: "account-test",
			}}, &configured)
			require.False(t, configured.Diagnostics.HasError())
			var response action.InvokeResponse
			update.Invoke(t.Context(), actionRequest(t, update, id, ref), &response)
			assert.EqualValues(t, 1, requests.Load())

			if test.wantError == "" {
				require.Empty(t, response.Diagnostics)
				return
			}
			require.Len(t, response.Diagnostics, 1)
			diagnostic := response.Diagnostics[0]
			assert.True(t, response.Diagnostics.HasError())
			assert.Contains(t, diagnostic.Detail(), test.wantError)
			assert.NotContains(t, diagnostic.Summary()+diagnostic.Detail(), current)
			assert.NotContains(t, diagnostic.Summary()+diagnostic.Detail(), replacement)
		})
	}

	entries, err := os.ReadDir(dumpDir)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestInvokeSocketPasswordUpdateRejectsInvalidInput(t *testing.T) {
	nullRef := types.ObjectNull(socketReferenceTypes)
	validRef := socketRefValue(types.StringValue("NAME"), types.StringValue("npl2"))
	for _, test := range []struct {
		name    string
		socket  any
		ref     types.Object
		missing string
		want    string
	}{
		{name: "no selector", ref: nullRef, want: "Set exactly one"},
		{name: "both selectors", socket: "socket-test", ref: validRef, want: "Set exactly one"},
		{name: "empty socket ID", socket: " ", ref: nullRef, want: "Socket ID is required"},
		{name: "unknown socket ID", socket: tftypes.UnknownValue, ref: nullRef, want: "Socket ID is required"},
		{name: "unknown ref", ref: types.ObjectUnknown(socketReferenceTypes), want: "Socket Reference Is Unknown"},
		{name: "invalid ref kind", ref: socketRefValue(types.StringValue("OTHER"), types.StringValue("npl2")), want: "Invalid Socket Reference Kind"},
		{name: "unknown ref input", ref: socketRefValue(types.StringValue("NAME"), types.StringUnknown()), want: "Socket Reference Input Is Required"},
		{name: "blank ref input", ref: socketRefValue(types.StringValue("NAME"), types.StringValue(" ")), want: "Socket Reference Input Is Required"},
		{name: "missing current password", socket: "socket-test", ref: nullRef, missing: envCurrentWebUI, want: envCurrentWebUI},
		{name: "missing new password", socket: "socket-test", ref: nullRef, missing: envNewWebUI, want: envNewWebUI},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(envCurrentWebUI, "test-current-"+t.Name())
			t.Setenv(envNewWebUI, "test-replacement-"+t.Name())
			if test.missing != "" {
				t.Setenv(test.missing, "")
			}

			update := NewAction("test").(*updatePasswordAction)
			update.service = &catoclient.Service{}
			// A nil client makes any attempted HTTP call fail the test.
			update.httpClient = nil
			var response action.InvokeResponse
			update.Invoke(t.Context(), actionRequest(t, update, test.socket, test.ref), &response)
			require.Len(t, response.Diagnostics, 1)
			diagnostic := response.Diagnostics[0]
			assert.Contains(t, diagnostic.Summary()+" "+diagnostic.Detail(), test.want)
		})
	}
}

var socketReferenceTypes = map[string]attr.Type{"by": types.StringType, "input": types.StringType}

func socketRefValue(by, input types.String) types.Object {
	return types.ObjectValueMust(socketReferenceTypes, map[string]attr.Value{"by": by, "input": input})
}

func actionRequest(t *testing.T, update *updatePasswordAction, id any, ref types.Object) action.InvokeRequest {
	t.Helper()
	var response action.SchemaResponse
	update.Schema(t.Context(), action.SchemaRequest{}, &response)
	refValue, err := ref.ToTerraformValue(t.Context())
	require.NoError(t, err)
	value := tftypes.NewValue(response.Schema.Type().TerraformType(t.Context()), map[string]tftypes.Value{
		"socket_id":  tftypes.NewValue(tftypes.String, id),
		"socket_ref": refValue,
	})
	return action.InvokeRequest{Config: tfsdk.Config{Schema: response.Schema, Raw: value}}
}
