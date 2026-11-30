package socketpassword

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

const (
	envCurrentWebUI = "CATO_SOCKET_WEBUI_CURRENT_PASSWORD"
	envNewWebUI     = "CATO_SOCKET_WEBUI_NEW_PASSWORD"
)

var _ action.ActionWithConfigure = &updatePasswordAction{}

type updatePasswordAction struct {
	service    *catoclient.Service
	httpClient *http.Client
	userAgent  string
}

func NewAction(version string) action.Action {
	return &updatePasswordAction{
		userAgent: "cato-terraform-" + version,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (a *updatePasswordAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_socket_webui_update_password"
}

func (a *updatePasswordAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Updates the WebUI administrator password for one connected Socket. " +
			"The provider reads both passwords from the environment at invocation time.",
		Attributes: map[string]schema.Attribute{
			"socket_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "ID of the connected Socket in the configured account.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *updatePasswordAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	service, ok := req.ProviderData.(*catoclient.Service)
	if !ok {
		resp.Diagnostics.AddError("Invalid Cato Provider Data", "The action could not obtain the configured Cato API connection.")
		return
	}
	a.service = service
}

func (a *updatePasswordAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var socketID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("socket_id"), &socketID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if socketID.IsUnknown() || strings.TrimSpace(socketID.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(path.Root("socket_id"), "Socket ID is required", "Supply the ID of a connected Socket.")
		return
	}
	if a.service == nil {
		resp.Diagnostics.AddError("Cato Provider Is Unconfigured", "Configure a Cato account and API credentials before invoking the action.")
		return
	}

	// Values read here never pass through Terraform configuration or its plan.
	currentPassword := os.Getenv(envCurrentWebUI)
	newPassword := os.Getenv(envNewWebUI)
	for _, password := range []struct{ name, value string }{
		{envCurrentWebUI, currentPassword},
		{envNewWebUI, newPassword},
	} {
		if password.value == "" {
			resp.Diagnostics.AddError("Socket WebUI Password Is Required",
				fmt.Sprintf("Set %s in the environment of the Terraform process.", password.name))
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if err := a.updatePassword(ctx, socketID.ValueString(), currentPassword, newPassword); err != nil {
		resp.Diagnostics.AddError("Unable to Update Socket WebUI Password", err.Error())
	}
}
