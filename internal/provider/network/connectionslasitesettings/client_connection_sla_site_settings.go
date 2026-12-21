package connectionslasitesettings

import (
	"context"
	"errors"
	"net/http"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato "github.com/catonetworks/cato-go-sdk"
	models "github.com/catonetworks/cato-go-sdk/models"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	nc "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/networkconfig"
)

// ResourceClient exposes the SDK calls used by this resource.
type ResourceClient interface {
	NetworkConfigConnectionSLASiteSettings(
		context.Context, string, models.NetworkConfigConnectionSLASiteSettingsInput, ...clientv2.RequestInterceptor,
	) (*cato.NetworkConfigConnectionSLASiteSettings, error)
	NetworkConfigConnectionSLAUpdateSiteSettings(
		context.Context, string, models.NetworkConfigConnectionSLAUpdateSiteSettingsInput, ...clientv2.RequestInterceptor,
	) (*cato.NetworkConfigConnectionSLAUpdateSiteSettings, error)
	SiteExists(context.Context, string, string) (bool, error)
}

type sdkClient struct{ *catoclient.ProviderSDKClient }

func (c sdkClient) NetworkConfigConnectionSLASiteSettings(
	ctx context.Context, accountID string, input models.NetworkConfigConnectionSLASiteSettingsInput,
	interceptors ...clientv2.RequestInterceptor,
) (*cato.NetworkConfigConnectionSLASiteSettings, error) {
	return c.ProviderSDKClient.NetworkConfigConnectionSLASiteSettings(ctx, accountID, input, append(interceptors, requireSiteSettingsField)...)
}

// A null siteSettings means inheritance. The generated client otherwise also
// decodes an omitted siteSettings key as nil.
func requireSiteSettingsField(
	ctx context.Context, req *http.Request, gql *clientv2.GQLRequestInfo, response any, next clientv2.RequestInterceptorFunc,
) error {
	result := response.(*cato.NetworkConfigConnectionSLASiteSettings)
	result.NetworkConfig = &cato.NetworkConfigConnectionSlaSiteSettings_NetworkConfig{}
	result.NetworkConfig.ConnectionSLA.SiteSettings = &cato.NetworkConfigConnectionSlaSiteSettings_NetworkConfig_ConnectionSLA_SiteSettings{}
	if err := next(ctx, req, gql, response); err != nil {
		return err
	}
	if result.NetworkConfig == nil {
		return errors.New("missing networkConfig response")
	}
	if item := result.NetworkConfig.ConnectionSLA.SiteSettings; item != nil && item.Site.ID == "" {
		return errors.New("missing siteSettings response or site ID")
	}
	return nil
}

func (c sdkClient) SiteExists(ctx context.Context, accountID, siteID string) (bool, error) {
	return nc.SiteExists(ctx, c.ProviderSDKClient, accountID, siteID)
}

func (r *siteSettingsResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return sdkClient{r.client.Catov2}
}
