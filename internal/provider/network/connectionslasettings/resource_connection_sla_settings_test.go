package connectionslasettings

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

const baselineSettings = `{
	"id":"opaque-sla-id",
	"activePassiveThresholds":{"mode":"SMART"},
	"activeActiveThresholds":{"mode":"CUSTOM","latencyMs":1200,"excludeLink":false},
	"keepalive":{},
	"lastResortLink":{"activateAfterSeconds":5},
	"reconnectToPreferredPop":{"enabled":true,"intervalMinutes":60}
}`

type slaRequest struct {
	Query     string                     `json:"query"`
	Variables map[string]json.RawMessage `json:"variables"`
}

func testAccountResource(t *testing.T, handler func(slaRequest) string) (*settingsResource, tfsdk.State) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body slaRequest
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		assert.Equal(t, `"12345"`, string(body.Variables["accountId"]))
		assert.Equal(t, "12345", r.Header.Get("x-account-id"))
		w.Header().Set("Content-Type", "application/json")
		_, err := fmt.Fprint(w, handler(body))
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)
	sdk, err := cato.New(server.URL, "test-key", "12345", server.Client(), nil)
	require.NoError(t, err)
	r := &settingsResource{client: &catoclient.Service{AccountId: "12345", Catov2: catoclient.NewProviderSDKClient(sdk)}}
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	return r, tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(t.Context()), nil)}
}

func accountResponse(leaf, payload string) string {
	return fmt.Sprintf(`{"data":{"networkConfig":{"connectionSla":{"%s":%s}}}}`, leaf, payload)
}

func accountConfig(t *testing.T, state tfsdk.State, groups nc.SLAGroups) (tfsdk.Config, tfsdk.Plan) {
	t.Helper()
	plan := tfsdk.Plan{Schema: state.Schema}
	require.False(t, plan.Set(t.Context(), settingsModel{SLAGroups: groups}).HasError())
	return tfsdk.Config{Schema: state.Schema, Raw: plan.Raw}, plan
}

func TestSettingsPatch(t *testing.T) {
	t.Parallel()
	baseline := baselineSettings
	queries, mutations := 0, 0
	r, state := testAccountResource(t, func(request slaRequest) string {
		if strings.HasPrefix(request.Query, "mutation ") {
			mutations++
			want := `{"lastResortLink":{"activateAfterSeconds":0},"reconnectToPreferredPop":{"enabled":false}}`
			if mutations == 2 {
				want = `{"lastResortLink":{"activateAfterSeconds":0}}`
			}
			assert.JSONEq(t, want, string(request.Variables["networkConfigConnectionSlaUpdateSettingsInput"]))
			baseline = strings.NewReplacer(`"activateAfterSeconds":5`, `"activateAfterSeconds":0`, `"enabled":true`, `"enabled":false`).Replace(baseline)
			return accountResponse("updateSettings", `{"settings":`+baseline+`}`)
		}
		queries++
		assert.Len(t, request.Variables, 1)
		return accountResponse("settings", baseline)
	})
	var groups = nc.SLAObjects(map[nc.SLAGroup]map[string]attr.Value{
		nc.SLALastResort: {"activate_after_seconds": types.Int64Value(0)},
		nc.SLAReconnect:  {"enabled": types.BoolValue(false), "interval_minutes": types.Int64Null()},
	})
	config, plan := accountConfig(t, state, groups)
	created := resource.CreateResponse{State: state}
	r.Create(t.Context(), resource.CreateRequest{Config: config, Plan: plan}, &created)
	require.False(t, created.Diagnostics.HasError(), created.Diagnostics)
	var saved settingsModel
	require.False(t, created.State.Get(t.Context(), &saved).HasError())
	require.Equal(t, "opaque-sla-id", saved.SettingsID.ValueString())
	require.Equal(t, types.Int64Value(1200), saved.ActiveActive.Attributes()["latency_ms"])
	require.Equal(t, types.Int64Value(60), saved.Reconnect.Attributes()["interval_minutes"])

	second := resource.UpdateResponse{State: created.State}
	r.Update(t.Context(), resource.UpdateRequest{State: created.State, Config: config, Plan: plan}, &second)
	require.False(t, second.Diagnostics.HasError(), second.Diagnostics)
	require.Equal(t, created.State.Raw, second.State.Raw)
	require.Equal(t, 1, mutations)
	require.Equal(t, 3, queries)

	baseline = strings.Replace(baseline, `"activateAfterSeconds":0`, `"activateAfterSeconds":5`, 1)
	drift := resource.ReadResponse{State: second.State}
	r.Read(t.Context(), resource.ReadRequest{State: second.State}, &drift)
	require.False(t, drift.Diagnostics.HasError(), drift.Diagnostics)
	corrected := resource.UpdateResponse{State: drift.State}
	r.Update(t.Context(), resource.UpdateRequest{State: drift.State, Config: config, Plan: plan}, &corrected)
	require.False(t, corrected.Diagnostics.HasError(), corrected.Diagnostics)
	require.Equal(t, created.State.Raw, corrected.State.Raw)
	require.Equal(t, 2, mutations)
}

func TestSettingsImport(t *testing.T) {
	t.Parallel()
	queries := 0
	r, state := testAccountResource(t, func(request slaRequest) string {
		assert.True(t, strings.HasPrefix(request.Query, "query "))
		assert.Len(t, request.Variables, 1)
		for _, field := range []string{"id", "activePassiveThresholds", "activeActiveThresholds", "keepalive", "lastResortLink", "reconnectToPreferredPop"} {
			assert.Contains(t, request.Query, field)
		}
		queries++
		return accountResponse("settings", baselineSettings)
	})
	bad := resource.ImportStateResponse{State: state}
	r.ImportState(t.Context(), resource.ImportStateRequest{ID: "98765"}, &bad)
	require.True(t, bad.Diagnostics.HasError())
	imported := resource.ImportStateResponse{State: state}
	r.ImportState(t.Context(), resource.ImportStateRequest{ID: "12345"}, &imported)
	require.False(t, imported.Diagnostics.HasError(), imported.Diagnostics)
	refreshed := resource.ReadResponse{State: imported.State}
	r.Read(t.Context(), resource.ReadRequest{State: imported.State}, &refreshed)
	require.False(t, refreshed.Diagnostics.HasError(), refreshed.Diagnostics)
	require.Equal(t, 1, queries)
}

func TestSettingsDestroy(t *testing.T) {
	t.Parallel()
	r, state := testAccountResource(t, func(slaRequest) string {
		t.Error("destroy must not call the API")
		return `{}`
	})
	resp := resource.DeleteResponse{State: state}
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError())
}

func TestSettingsReadFailures(t *testing.T) {
	t.Parallel()
	for name, payload := range map[string]string{
		"null settings":    accountResponse("settings", "null"),
		"missing ID":       accountResponse("settings", "{}"),
		"permission error": `{"errors":[{"message":"Forbidden","extensions":{"code":"FORBIDDEN"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, state := testAccountResource(t, func(slaRequest) string { return payload })
			require.False(t, state.Set(t.Context(), settingsModel{ID: types.StringValue("12345"), SLAGroups: nc.SLAObjects(nil)}).HasError())
			resp := resource.ReadResponse{State: state}
			r.Read(t.Context(), resource.ReadRequest{State: state}, &resp)
			require.True(t, resp.Diagnostics.HasError())
			require.Equal(t, state.Raw, resp.State.Raw)
		})
	}
}

func TestSettingsSMARTReset(t *testing.T) {
	t.Parallel()
	live := baselineSettings
	writes := 0
	r, state := testAccountResource(t, func(request slaRequest) string {
		if strings.HasPrefix(request.Query, "mutation ") {
			writes++
			assert.JSONEq(t, `{"activeActiveThresholds":{"mode":"SMART"}}`, string(request.Variables["networkConfigConnectionSlaUpdateSettingsInput"]))
			live = strings.Replace(live, `"mode":"CUSTOM","latencyMs":1200`, `"mode":"SMART"`, 1)
			return accountResponse("updateSettings", `{"settings":`+live+`}`)
		}
		return accountResponse("settings", live)
	})
	fields := map[string]attr.Value{
		"mode": types.StringValue("SMART"), "exclude_link": types.BoolNull(),
		"latency_ms": types.Int64Null(), "jitter_ms": types.Int64Null(),
		"exclusion_duration_seconds": types.Int64Null(), "packet_loss_percent": types.Int64Null(),
	}
	groups := func() nc.SLAGroups {
		return nc.SLAObjects(map[nc.SLAGroup]map[string]attr.Value{nc.SLAActiveActive: fields})
	}
	fields["latency_ms"] = types.Int64Value(250)
	config, plan := accountConfig(t, state, groups())
	invalid := resource.CreateResponse{State: state}
	r.Create(t.Context(), resource.CreateRequest{Config: config, Plan: plan}, &invalid)
	require.True(t, invalid.Diagnostics.HasError())
	require.Zero(t, writes)
	fields["latency_ms"] = types.Int64Null()
	config, plan = accountConfig(t, state, groups())
	reset := resource.CreateResponse{State: state}
	r.Create(t.Context(), resource.CreateRequest{Config: config, Plan: plan}, &reset)
	require.False(t, reset.Diagnostics.HasError(), reset.Diagnostics)
	require.Equal(t, 1, writes)
	var saved settingsModel
	require.False(t, reset.State.Get(t.Context(), &saved).HasError())
	require.Equal(t, types.StringValue("SMART"), saved.ActiveActive.Attributes()["mode"])
}
