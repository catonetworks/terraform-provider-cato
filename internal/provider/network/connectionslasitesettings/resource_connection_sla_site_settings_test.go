package connectionslasitesettings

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

type slaRequest struct {
	Query     string                     `json:"query"`
	Variables map[string]json.RawMessage `json:"variables"`
}

func testSiteResource(t *testing.T, handler func(slaRequest) string) (*siteSettingsResource, tfsdk.State) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body slaRequest
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		account := body.Variables["accountId"]
		if strings.HasPrefix(body.Query, "query entityLookup") {
			account = body.Variables["accountID"]
		}
		assert.Equal(t, `"12345"`, string(account))
		assert.Equal(t, "12345", r.Header.Get("x-account-id"))
		w.Header().Set("Content-Type", "application/json")
		_, err := fmt.Fprint(w, handler(body))
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)
	sdk, err := cato.New(server.URL, "test-key", "12345", server.Client(), nil)
	require.NoError(t, err)
	r := &siteSettingsResource{client: &catoclient.Service{AccountId: "12345", Catov2: catoclient.NewProviderSDKClient(sdk)}}
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	return r, tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(t.Context()), nil)}
}

const (
	siteRefJSON    = `"site":{"id":"9876","name":"Test site"}`
	keepaliveJSON  = `"keepalive":{"primaryIntervalSeconds":6}`
	unrelatedJSON  = `"activeActiveThresholds":{"mode":"CUSTOM","latencyMs":500,"excludeLink":false}`
	lastResortJSON = `"lastResortLink":{"activateAfterSeconds":0}`
)

func siteResponse(leaf, payload string) string {
	return fmt.Sprintf(`{"data":{"networkConfig":{"connectionSla":{%q:%s}}}}`, leaf, payload)
}

func siteFixture(groups ...string) string {
	return `{` + strings.Join(append([]string{siteRefJSON}, groups...), ",") + `}`
}

func testGroups(group nc.SLAGroup, field string, value int64) nc.SLAGroups {
	fields := map[string]attr.Value{field: types.Int64Value(value)}
	if group == nc.SLAKeepalive {
		fields["secondary_interval_seconds"] = types.Int64Null()
		fields["last_resort_interval_seconds"] = types.Int64Null()
	}
	return nc.SLAObjects(map[nc.SLAGroup]map[string]attr.Value{group: fields})
}

func TestSitePatchPreservesUnmanagedGroups(t *testing.T) {
	t.Parallel()
	live := siteFixture(keepaliveJSON, unrelatedJSON)
	mutations := 0
	r, state := testSiteResource(t, func(request slaRequest) string {
		if strings.HasPrefix(request.Query, "mutation ") {
			mutations++
			assert.JSONEq(t, `{"siteSettings":[{"site":{"by":"ID","input":"9876"},"lastResortLink":{"overrideAccount":true,"activateAfterSeconds":0},"keepalive":{"overrideAccount":false}}]}`, string(request.Variables["networkConfigConnectionSlaUpdateSiteSettingsInput"]))
			live = siteFixture(lastResortJSON, unrelatedJSON)
			return siteResponse("updateSiteSettings", `{"siteSettings":[`+live+`]}`)
		}
		assert.JSONEq(t, `{"site":{"by":"ID","input":"9876"}}`, string(request.Variables["networkConfigConnectionSlaSiteSettingsInput"]))
		return siteResponse("siteSettings", live)
	})
	require.False(t, state.Set(t.Context(), r.model("9876", testGroups(nc.SLAKeepalive, "primary_interval_seconds", 6))).HasError())
	plan := tfsdk.Plan{Schema: state.Schema}
	desired := testGroups(nc.SLALastResort, "activate_after_seconds", 0)
	require.False(t, plan.Set(t.Context(), r.model("9876", desired)).HasError())
	req := resource.UpdateRequest{Config: tfsdk.Config{Schema: state.Schema, Raw: plan.Raw}, Plan: plan, State: state}
	applied := resource.UpdateResponse{State: state}
	r.Update(t.Context(), req, &applied)
	require.False(t, applied.Diagnostics.HasError(), applied.Diagnostics)
	var saved siteSettingsModel
	require.False(t, applied.State.Get(t.Context(), &saved).HasError())
	require.Equal(t, desired, saved.SLAGroups)
	req.State = applied.State
	r.Update(t.Context(), req, &applied)
	require.False(t, applied.Diagnostics.HasError(), applied.Diagnostics)
	require.Equal(t, 1, mutations)
}

func TestSiteLastOverrideRemoved(t *testing.T) {
	t.Parallel()
	current := siteFixture(lastResortJSON)
	writes := 0
	r, state := testSiteResource(t, func(request slaRequest) string {
		if strings.HasPrefix(request.Query, "mutation ") {
			writes++
			assert.JSONEq(t, `{"siteSettings":[{"site":{"by":"ID","input":"9876"},"lastResortLink":{"overrideAccount":false}}]}`, string(request.Variables["networkConfigConnectionSlaUpdateSiteSettingsInput"]))
			current = "null"
			return siteResponse("updateSiteSettings", `{"siteSettings":[]}`)
		}
		return siteResponse("siteSettings", current)
	})
	model := r.model("9876", testGroups(nc.SLALastResort, "activate_after_seconds", 0))
	require.False(t, state.Set(t.Context(), model).HasError())
	wrongAccount := model
	wrongAccount.AccountID = types.StringValue("43210")
	badState := state
	require.False(t, badState.Set(t.Context(), wrongAccount).HasError())
	denied := resource.DeleteResponse{State: badState}
	r.Delete(t.Context(), resource.DeleteRequest{State: badState}, &denied)
	require.True(t, denied.Diagnostics.HasError())
	require.Zero(t, writes)
	deleted := resource.DeleteResponse{State: state}
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &deleted)
	require.False(t, deleted.Diagnostics.HasError(), deleted.Diagnostics)
	require.Equal(t, 1, writes)
	refreshed := resource.ReadResponse{State: state}
	r.Read(t.Context(), resource.ReadRequest{State: state}, &refreshed)
	require.False(t, refreshed.Diagnostics.HasError(), refreshed.Diagnostics)
	require.True(t, refreshed.State.Raw.IsNull())
	inherited := resource.ImportStateResponse{State: state}
	r.ImportState(t.Context(), resource.ImportStateRequest{ID: "9876"}, &inherited)
	require.True(t, inherited.Diagnostics.HasError())
}

func TestSiteImportAndDrift(t *testing.T) {
	t.Parallel()
	live := siteFixture(keepaliveJSON, lastResortJSON)
	r, state := testSiteResource(t, func(request slaRequest) string {
		assert.True(t, strings.HasPrefix(request.Query, "query "))
		return siteResponse("siteSettings", live)
	})
	imported := resource.ImportStateResponse{State: state}
	r.ImportState(t.Context(), resource.ImportStateRequest{ID: "9876"}, &imported)
	require.False(t, imported.Diagnostics.HasError(), imported.Diagnostics)
	var model siteSettingsModel
	require.False(t, imported.State.Get(t.Context(), &model).HasError())
	require.Equal(t, "12345", model.AccountID.ValueString())
	require.Equal(t, "9876", model.SiteID.ValueString())
	require.False(t, model.Keepalive.IsNull())
	require.False(t, model.LastResort.IsNull())
	live = siteFixture(keepaliveJSON, `"lastResortLink":{"activateAfterSeconds":3}`, unrelatedJSON)
	refreshed := resource.ReadResponse{State: imported.State}
	r.Read(t.Context(), resource.ReadRequest{State: imported.State}, &refreshed)
	require.False(t, refreshed.Diagnostics.HasError(), refreshed.Diagnostics)
	require.False(t, refreshed.State.Get(t.Context(), &model).HasError())
	require.True(t, model.ActiveActive.IsNull())
	require.Equal(t, types.Int64Value(3), model.LastResort.Attributes()["activate_after_seconds"])
}

func TestSiteReadFailures(t *testing.T) {
	t.Parallel()
	for name, payload := range map[string]string{
		"other site":             siteResponse("siteSettings", `{"site":{"id":"6666"}}`),
		"missing network config": `{"data":{"networkConfig":null}}`,
		"missing connection SLA": `{"data":{"networkConfig":{}}}`,
		"missing site settings":  `{"data":{"networkConfig":{"connectionSla":{}}}}`,
		"denied":                 `{"errors":[{"message":"Forbidden","extensions":{"code":"FORBIDDEN"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, state := testSiteResource(t, func(slaRequest) string { return payload })
			require.False(t, state.Set(t.Context(), r.model("9876", testGroups(nc.SLALastResort, "activate_after_seconds", 0))).HasError())
			refreshed := resource.ReadResponse{State: state}
			r.Read(t.Context(), resource.ReadRequest{State: state}, &refreshed)
			require.True(t, refreshed.Diagnostics.HasError())
			require.Equal(t, state.Raw, refreshed.State.Raw)
		})
	}
}

func TestSiteRejectsSilentAdoption(t *testing.T) {
	t.Parallel()
	r, state := testSiteResource(t, func(request slaRequest) string {
		assert.True(t, strings.HasPrefix(request.Query, "query "))
		return siteResponse("siteSettings", siteFixture(lastResortJSON))
	})
	plan := tfsdk.Plan{Schema: state.Schema}
	require.False(t, plan.Set(t.Context(), r.model("9876", testGroups(nc.SLALastResort, "activate_after_seconds", 3))).HasError())
	created := resource.CreateResponse{State: state}
	r.Create(t.Context(), resource.CreateRequest{Config: tfsdk.Config{Schema: state.Schema, Raw: plan.Raw}, Plan: plan}, &created)
	require.True(t, created.Diagnostics.HasError())
	require.True(t, created.State.Raw.IsNull())
}

func TestSiteCreateRecordsOverrideWhenCustomResolvesToSmart(t *testing.T) {
	t.Parallel()
	live := "null"
	writes := 0
	r, state := testSiteResource(t, func(request slaRequest) string {
		if strings.HasPrefix(request.Query, "mutation ") {
			writes++
			assert.JSONEq(t, `{"siteSettings":[{"site":{"by":"ID","input":"9876"},"activeActiveThresholds":{"overrideAccount":true,"mode":"CUSTOM","latencyMs":100}}]}`, string(request.Variables["networkConfigConnectionSlaUpdateSiteSettingsInput"]))
			live = siteFixture(`"activeActiveThresholds":{"mode":"SMART","latencyMs":100}`, keepaliveJSON)
			return siteResponse("updateSiteSettings", `{"siteSettings":[`+live+`]}`)
		}
		return siteResponse("siteSettings", live)
	})
	fields := map[string]attr.Value{
		"mode": types.StringValue("CUSTOM"), "latency_ms": types.Int64Value(100),
		"packet_loss_percent": types.Int64Null(), "jitter_ms": types.Int64Null(),
		"exclude_link": types.BoolNull(), "exclusion_duration_seconds": types.Int64Null(),
	}
	plan := tfsdk.Plan{Schema: state.Schema}
	configure := func() {
		t.Helper()
		groups := nc.SLAObjects(map[nc.SLAGroup]map[string]attr.Value{nc.SLAActiveActive: fields})
		require.False(t, plan.Set(t.Context(), r.model("9876", groups)).HasError())
	}
	configure()
	created := resource.CreateResponse{State: state}
	r.Create(t.Context(), resource.CreateRequest{Config: tfsdk.Config{Schema: state.Schema, Raw: plan.Raw}, Plan: plan}, &created)
	require.True(t, created.Diagnostics.HasError())
	require.Equal(t, "Settings resolve to SMART", created.Diagnostics.Errors()[0].Summary())
	var saved siteSettingsModel
	require.False(t, created.State.Get(t.Context(), &saved).HasError())
	require.Equal(t, "9876", saved.SiteID.ValueString())
	require.Equal(t, types.StringValue("SMART"), saved.ActiveActive.Attributes()["mode"])
	require.True(t, saved.Keepalive.IsNull(), "do not adopt unrelated overrides on error")

	fields["mode"] = types.StringNull()
	configure()
	updated := resource.UpdateResponse{State: created.State}
	r.Update(t.Context(), resource.UpdateRequest{
		Config: tfsdk.Config{Schema: state.Schema, Raw: plan.Raw}, Plan: plan, State: created.State,
	}, &updated)
	require.False(t, updated.Diagnostics.HasError(), updated.Diagnostics)
	require.Equal(t, 1, writes, "corrected configuration already matches the persisted override")
}

func TestSiteDeletedParent(t *testing.T) {
	t.Parallel()
	for name, lookup := range map[string]string{
		"absent":    `{"data":{"entityLookup":{"items":[],"total":0}}}`,
		"present":   `{"data":{"entityLookup":{"items":[{"entity":{"id":"9876"}}],"total":1}}}`,
		"malformed": `{"data":{"entityLookup":{"items":[],"total":1}}}`,
		"denied":    `{"errors":[{"message":"Forbidden","extensions":{"code":"FORBIDDEN"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lookups := 0
			r, state := testSiteResource(t, func(request slaRequest) string {
				if strings.HasPrefix(request.Query, "query entityLookup") {
					lookups++
					assert.JSONEq(t, `["9876"]`, string(request.Variables["entityIDs"]))
					assert.JSONEq(t, `"site"`, string(request.Variables["type"]))
					return lookup
				}
				assert.True(t, strings.HasPrefix(request.Query, "query networkConfigConnectionSlaSiteSettings"), "deleted-parent handling must not mutate")
				return `{"errors":[{"message":"Downstream failure","path":["networkConfig","connectionSla","siteSettings"],"extensions":{"code":"DOWNSTREAM_SERVICE_ERROR"}}]}`
			})
			require.False(t, state.Set(t.Context(), r.model("9876", testGroups(nc.SLALastResort, "activate_after_seconds", 0))).HasError())
			refreshed := resource.ReadResponse{State: state}
			r.Read(t.Context(), resource.ReadRequest{State: state}, &refreshed)
			deleted := resource.DeleteResponse{State: state}
			r.Delete(t.Context(), resource.DeleteRequest{State: state}, &deleted)
			require.Equal(t, 2, lookups)
			if name == "absent" {
				require.False(t, refreshed.Diagnostics.HasError(), refreshed.Diagnostics)
				require.True(t, refreshed.State.Raw.IsNull())
				require.False(t, deleted.Diagnostics.HasError(), deleted.Diagnostics)
			} else {
				require.True(t, refreshed.Diagnostics.HasError())
				require.Equal(t, state.Raw, refreshed.State.Raw)
				require.True(t, deleted.Diagnostics.HasError())
			}
		})
	}
}
