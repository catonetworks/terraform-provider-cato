//go:build acctest

package connection_sla

import (
	"context"
	"fmt"
	"testing"
	"time"

	models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func disposableSite(t *testing.T) (site liveSLA, remove func()) {
	t.Helper()
	sdk := liveClient(t)
	accountID := acc.CatoAccountID
	created, err := sdk.SiteAddSocketSite(t.Context(), models.AddSocketSiteInput{
		Name: acc.GetRandName("connection_sla"), SiteType: models.SiteTypeBranch,
		ConnectionType:     models.SiteConnectionTypeEnumSocketX1600,
		NativeNetworkRange: acc.GetRandNetworkPrefix() + ".0/24",
		SiteLocation:       &models.AddSiteLocationInput{CountryCode: "GB", Timezone: "Europe/London"},
	}, accountID)
	require.NoError(t, err)
	siteID := created.GetSite().GetAddSocketSite().GetSiteID()
	require.NotEmpty(t, siteID)
	site = liveSLA{sdk: sdk, accountID: accountID, siteID: siteID}
	removed := false
	remove = func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if !removed {
			_, err := sdk.SiteRemoveSite(ctx, siteID, accountID)
			require.NoError(t, err)
			removed = true
		}
		require.NoError(t, site.checkAbsent(ctx))
	}
	t.Cleanup(remove)
	return site, remove
}

func (f liveSLA) checkAbsent(ctx context.Context) error {
	found, err := f.sdk.EntityLookup(ctx, f.accountID, models.EntityTypeSite, nil, nil, nil, nil, []string{f.siteID}, nil, nil, nil)
	if err != nil {
		return err
	}
	result := found.GetEntityLookup()
	if result.GetItems() == nil || len(result.Items) != 0 || result.Total == nil || *result.Total != 0 {
		return fmt.Errorf("disposable site %s remains or its lookup was malformed", f.siteID)
	}
	return nil
}

func TestAccConnectionSLASiteGroups(t *testing.T) {
	f, _ := disposableSite(t)
	config := func(activeActive, reconnect string) string {
		return fmt.Sprintf(`
resource "cato_connection_sla_site_settings" "test" {
  site_id = %q
  active_passive_thresholds = { mode = "SMART" }
  active_active_thresholds = { %s }
  keepalive = { primary_interval_seconds = 6 }
  reconnect_to_preferred_pop = { %s }
}
`, f.siteID, activeActive, reconnect)
	}
	initial := config("mode = \"CUSTOM\", exclude_link = true, exclusion_duration_seconds = 60", "enabled = true, interval_minutes = 60")
	updated := config("mode = \"SMART\"", "enabled = false")
	check := func(mode models.NetworkConfigConnectionSLAMode, enabled bool) resource.TestCheckFunc {
		return func(*terraform.State) error {
			site, err := f.site(t.Context())
			if err != nil {
				return err
			}
			require.NotNil(t, site)
			smart := models.NetworkConfigConnectionSLAModeSmart
			require.Equal(t, &smart, site.GetActivePassiveThresholds().GetMode())
			link := site.GetActiveActiveThresholds()
			require.Equal(t, &mode, link.GetMode())
			require.Equal(t, enabled, link.GetExcludeLink())
			if enabled {
				require.Equal(t, new(int64(60)), link.GetExclusionDurationSeconds())
			} else {
				require.Nil(t, link.GetExclusionDurationSeconds())
			}
			require.Equal(t, new(int64(6)), site.GetKeepalive().GetPrimaryIntervalSeconds())
			reconnect := site.GetReconnectToPreferredPop()
			require.Equal(t, enabled, reconnect.GetEnabled())
			require.Equal(t, new(int64(60)), reconnect.GetIntervalMinutes())
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: initial, Check: check(models.NetworkConfigConnectionSLAModeCustom, true)},
			{Config: initial, PlanOnly: true},
			{Config: updated, Check: check(models.NetworkConfigConnectionSLAModeSmart, false)},
			{Config: updated, PlanOnly: true},
		},
		CheckDestroy: func(*terraform.State) error {
			site, err := f.site(t.Context())
			if err != nil {
				return err
			}
			require.Nil(t, site, "destroy restores inheritance for all managed groups")
			return nil
		},
	})
}

func TestAccConnectionSLASiteDeletedParent(t *testing.T) {
	for _, action := range []string{"refresh", "destroy"} {
		t.Run(action, func(t *testing.T) {
			f, remove := disposableSite(t)
			config := fmt.Sprintf(`
resource "cato_connection_sla_site_settings" "test" {
  site_id = %q
  last_resort_link = { activate_after_seconds = 5 }
}
`, f.siteID)
			step := resource.TestStep{Config: config, PreConfig: remove, Destroy: action == "destroy"}
			if action == "refresh" {
				step.Config = ""
				step.RefreshState = true
				step.ExpectNonEmptyPlan = true
				step.Check = func(state *terraform.State) error {
					if _, exists := state.RootModule().Resources["cato_connection_sla_site_settings.test"]; exists {
						return fmt.Errorf("deleted site override remains in state")
					}
					return nil
				}
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: config}, step},
				CheckDestroy:             func(*terraform.State) error { return f.checkAbsent(t.Context()) },
			})
		})
	}
}
