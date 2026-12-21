//go:build acctest

package connection_sla

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"testing"
	"time"

	cato "github.com/catonetworks/cato-go-sdk"
	models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func liveClient(t *testing.T) *cato.Client {
	t.Helper()
	if os.Getenv("TF_ACC") != "1" || os.Getenv("TFACC_ENABLE_CONNECTION_SLA_CRUD") != "true" {
		t.Skip("set TF_ACC=1 and TFACC_ENABLE_CONNECTION_SLA_CRUD=true for a disposable test account and site")
	}
	acc.CheckCMAVars(t)()
	require.NotEmpty(t, acc.CatoAccountID)
	require.Equal(t, acc.CatoAccountID, os.Getenv("TFACC_CONNECTION_SLA_ALLOWED_ACCOUNT_ID"))
	endpoint, err := url.Parse(acc.CatoEndpoint)
	require.NoError(t, err)
	require.Equal(t, "https", endpoint.Scheme)
	require.NotEmpty(t, endpoint.Hostname())
	require.Nil(t, endpoint.User)
	require.Equal(t, "true", os.Getenv("DISABLE_POLICY_RULE_CLEANUP"))
	require.Empty(t, os.Getenv("TF_ACC_MOCK"))
	sdk, err := cato.New(acc.CatoEndpoint, acc.CatoToken, acc.CatoAccountID, &http.Client{Timeout: time.Minute}, nil)
	require.NoError(t, err)
	return sdk
}

func TestAccConnectionSLA(t *testing.T) {
	sdk := liveClient(t)
	siteID := os.Getenv("TFACC_CONNECTION_SLA_SITE_ID")
	require.Regexp(t, regexp.MustCompile(`^\d+$`), siteID)
	f := liveSLA{sdk: sdk, accountID: acc.CatoAccountID, siteID: siteID}
	originalAccount, err := f.account(t.Context())
	require.NoError(t, err)
	originalSite, err := f.site(t.Context())
	require.NoError(t, err)
	require.NotNil(t, originalAccount.GetLastResortLink().GetActivateAfterSeconds(), "test needs a restorable account value")
	require.NotNil(t, originalSite.GetKeepalive(), "fixture site must have an unrelated keepalive override")
	require.Nil(t, originalSite.GetLastResortLink(), "fixture site must inherit last-resort settings")
	baseline := *originalAccount.LastResortLink.ActivateAfterSeconds
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		currentSite, siteErr := f.site(ctx)
		if siteErr == nil && currentSite.GetLastResortLink() != nil {
			siteErr = f.setSite(ctx, false, nil)
		}
		if siteErr != nil {
			t.Errorf("restore last-resort site inheritance: %v", siteErr)
		}
		if err := f.setAccount(ctx, baseline); err != nil {
			t.Errorf("restore account last-resort value: %v", err)
		}
		restoredAccount, err := f.account(ctx)
		require.NoError(t, err)
		require.Equal(t, originalAccount, restoredAccount)
		restoredSite, err := f.site(ctx)
		require.NoError(t, err)
		require.Equal(t, originalSite, restoredSite)
	})

	config := func(account, site int64) string {
		return fmt.Sprintf(`
resource "cato_connection_sla_settings" "test" {
  last_resort_link = { activate_after_seconds = %d }
}
resource "cato_connection_sla_site_settings" "test" {
  site_id = %q
  last_resort_link = { activate_after_seconds = %d }
}
`, account, siteID, site)
	}
	initialAccount, updatedAccount, driftAccount := (baseline+1)%32768, (baseline+2)%32768, (baseline+3)%32768
	initial, updated := config(initialAccount, 5), config(updatedAccount, 7)
	check := func(account, site int64) resource.TestCheckFunc {
		return func(*terraform.State) error {
			actualAccount, err := f.account(t.Context())
			if err != nil {
				return err
			}
			actualSite, err := f.site(t.Context())
			if err != nil {
				return err
			}
			require.Equal(t, &account, actualAccount.GetLastResortLink().GetActivateAfterSeconds())
			require.Equal(t, &site, actualSite.GetLastResortLink().GetActivateAfterSeconds())
			require.Equal(t, originalSite.Keepalive, actualSite.GetKeepalive())
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: initial, Check: check(initialAccount, 5)},
			{Config: initial, PlanOnly: true},
			{ResourceName: "cato_connection_sla_settings.test", ImportState: true, ImportStateVerify: true},
			{ResourceName: "cato_connection_sla_site_settings.test", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{
				"active_passive_thresholds", "active_active_thresholds", "keepalive", "reconnect_to_preferred_pop",
			}},
			{Config: updated, Check: check(updatedAccount, 7)},
			{Config: updated, PlanOnly: true},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: true, PreConfig: func() {
				driftSite := int64(8)
				require.NoError(t, f.setAccount(t.Context(), driftAccount))
				require.NoError(t, f.setSite(t.Context(), true, &driftSite))
			}},
			{Config: updated, Check: check(updatedAccount, 7)},
			{Config: updated, PlanOnly: true},
		},
		CheckDestroy: func(*terraform.State) error {
			account, err := f.account(t.Context())
			if err != nil {
				return err
			}
			site, err := f.site(t.Context())
			if err != nil {
				return err
			}
			require.Equal(t, &updatedAccount, account.GetLastResortLink().GetActivateAfterSeconds())
			require.Equal(t, originalSite, site)
			return nil
		},
	})
}

type liveSLA struct {
	sdk               *cato.Client
	accountID, siteID string
}

func (f liveSLA) ref() *models.SiteRefInput {
	return &models.SiteRefInput{By: models.ObjectRefByID, Input: f.siteID}
}

func (f liveSLA) account(ctx context.Context) (*cato.NetworkConfigConnectionSlaSettings_NetworkConfig_ConnectionSLA_Settings, error) {
	result, err := f.sdk.NetworkConfigConnectionSLASettings(ctx, f.accountID)
	return result.GetNetworkConfig().GetConnectionSLA().GetSettings(), err
}

func (f liveSLA) site(ctx context.Context) (*cato.NetworkConfigConnectionSlaSiteSettings_NetworkConfig_ConnectionSLA_SiteSettings, error) {
	result, err := f.sdk.NetworkConfigConnectionSLASiteSettings(ctx, f.accountID, models.NetworkConfigConnectionSLASiteSettingsInput{Site: f.ref()})
	return result.GetNetworkConfig().GetConnectionSLA().GetSiteSettings(), err
}

func (f liveSLA) setAccount(ctx context.Context, value int64) error {
	_, err := f.sdk.NetworkConfigConnectionSLAUpdateSettings(ctx, f.accountID, models.NetworkConfigConnectionSLAUpdateSettingsInput{
		LastResortLink: &models.NetworkConfigConnectionSLALastResortLinkInput{ActivateAfterSeconds: &value},
	})
	return err
}

func (f liveSLA) setSite(ctx context.Context, override bool, value *int64) error {
	_, err := f.sdk.NetworkConfigConnectionSLAUpdateSiteSettings(ctx, f.accountID, models.NetworkConfigConnectionSLAUpdateSiteSettingsInput{
		SiteSettings: []*models.NetworkConfigConnectionSLASiteSettingsUpdateInput{{
			Site:           f.ref(),
			LastResortLink: &models.NetworkConfigConnectionSLASiteLastResortLinkInput{OverrideAccount: &override, ActivateAfterSeconds: value},
		}},
	})
	return err
}
