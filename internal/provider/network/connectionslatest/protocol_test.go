package connectionslatest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider"
)

func TestConnectionSLATerraformLifecycle(t *testing.T) {
	t.Setenv("DISABLE_POLICY_RULE_CLEANUP", "true")
	t.Setenv("CATO_VERSION_CHECK_DISABLED", "true")
	backend := &slaBackend{account: 4}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backend.serve(t, w, r)
	}))
	defer server.Close()
	config := func(account, site int) string {
		return fmt.Sprintf(`
provider "cato" {
  baseurl = %q
  account_id = "12345"
  token = "test-key"
  retry_max = 0
}
resource "cato_connection_sla_settings" "test" {
  last_resort_link = { activate_after_seconds = %d }
}
resource "cato_connection_sla_site_settings" "test" {
  site_id = "9876"
  last_resort_link = { activate_after_seconds = %d }
}
`, server.URL, account, site)
	}
	initial, updated := config(0, 2), config(6, 7)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){"cato": providerserver.NewProtocol6WithError(provider.New("test")())},
		Steps: []resource.TestStep{
			{Config: initial},
			{Config: initial, PlanOnly: true},
			{ResourceName: "cato_connection_sla_settings.test", ImportState: true, ImportStateVerify: true},
			{ResourceName: "cato_connection_sla_site_settings.test", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"keepalive"}},
			{Config: updated},
			{Config: updated, PlanOnly: true},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: true, PreConfig: func() {
				backend.mu.Lock()
				defer backend.mu.Unlock()
				backend.account = 11
				drift := 12
				backend.site = &drift
			}},
			{Config: updated},
			{Config: updated, PlanOnly: true},
		},
	})
	backend.mu.Lock()
	defer backend.mu.Unlock()
	require.Equal(t, 6, backend.account, "destroy preserves account values")
	require.Nil(t, backend.site, "destroy clears the managed site override")
	require.Equal(t, 3, backend.accountWrites)
	require.Equal(t, 4, backend.siteWrites)
}

type slaBackend struct {
	mu                        sync.Mutex
	account                   int
	site                      *int
	accountWrites, siteWrites int
}

func (b *slaBackend) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var req struct {
		Operation string                     `json:"operationName"`
		Variables map[string]json.RawMessage `json:"variables"`
	}
	if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&req)) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	assert.JSONEq(t, `"12345"`, string(req.Variables["accountId"]))
	leaf, value := "", ""
	switch req.Operation {
	case "networkConfigConnectionSlaSettings":
		leaf, value = "settings", b.accountResult()
	case "networkConfigConnectionSlaSiteSettings":
		leaf, value = "siteSettings", b.siteResult()
	case "networkConfigConnectionSlaUpdateSettings":
		var input struct {
			LastResort struct{ ActivateAfterSeconds int } `json:"lastResortLink"`
		}
		if !assert.NoError(t, json.Unmarshal(req.Variables["networkConfigConnectionSlaUpdateSettingsInput"], &input)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		b.account = input.LastResort.ActivateAfterSeconds
		b.accountWrites++
		leaf, value = "updateSettings", `{"settings":`+b.accountResult()+`}`
	case "networkConfigConnectionSlaUpdateSiteSettings":
		var input struct {
			SiteSettings []struct {
				Site       struct{ By, Input string }
				LastResort struct {
					OverrideAccount      bool
					ActivateAfterSeconds int
				} `json:"lastResortLink"`
			}
		}
		raw := req.Variables["networkConfigConnectionSlaUpdateSiteSettingsInput"]
		if !assert.NoError(t, json.Unmarshal(raw, &input)) || !assert.Len(t, input.SiteSettings, 1) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		site := input.SiteSettings[0]
		assert.Equal(t, "ID", site.Site.By)
		assert.Equal(t, "9876", site.Site.Input)
		assert.NotContains(t, string(raw), "keepalive")
		b.site = nil
		if site.LastResort.OverrideAccount {
			b.site = &site.LastResort.ActivateAfterSeconds
		}
		b.siteWrites++
		leaf, value = "updateSiteSettings", `{"siteSettings":[`+b.siteResult()+`]}`
	default:
		assert.Fail(t, "unexpected operation", req.Operation)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, err := fmt.Fprintf(w, `{"data":{"networkConfig":{"connectionSla":{"%s":%s}}}}`, leaf, value)
	assert.NoError(t, err)
}

func (b *slaBackend) accountResult() string {
	return fmt.Sprintf(`{"id":"opaque","activePassiveThresholds":{"mode":"SMART"},"activeActiveThresholds":{"mode":"SMART"},"keepalive":{},"reconnectToPreferredPop":{"enabled":false},"lastResortLink":{"activateAfterSeconds":%d}}`, b.account)
}

func (b *slaBackend) siteResult() string {
	lastResort := "null"
	if b.site != nil {
		lastResort = fmt.Sprintf(`{"activateAfterSeconds":%d}`, *b.site)
	}
	return `{"site":{"id":"9876"},"keepalive":{"primaryIntervalSeconds":4},"lastResortLink":` + lastResort + `}`
}
