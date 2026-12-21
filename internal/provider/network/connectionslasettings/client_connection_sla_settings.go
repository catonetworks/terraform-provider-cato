package connectionslasettings

import (
	"context"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato "github.com/catonetworks/cato-go-sdk"
	models "github.com/catonetworks/cato-go-sdk/models"
)

// ResourceClient exposes the SDK calls used by this resource.
type ResourceClient interface {
	NetworkConfigConnectionSLASettings(
		context.Context, string, ...clientv2.RequestInterceptor,
	) (*cato.NetworkConfigConnectionSLASettings, error)
	NetworkConfigConnectionSLAUpdateSettings(
		context.Context, string, models.NetworkConfigConnectionSLAUpdateSettingsInput, ...clientv2.RequestInterceptor,
	) (*cato.NetworkConfigConnectionSLAUpdateSettings, error)
}

func (r *settingsResource) resourceAPI() ResourceClient {
	if r.apiClient != nil {
		return r.apiClient
	}
	return r.client.Catov2
}
