package socketpassword

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
)

const (
	envCurrentWebUI = "CATO_SOCKET_WEBUI_CURRENT_PASSWORD"
	envNewWebUI     = "CATO_SOCKET_WEBUI_NEW_PASSWORD"
)

var _ action.ActionWithConfigure = &updatePasswordAction{}

type socketReference struct {
	By    types.String `tfsdk:"by"`
	Input types.String `tfsdk:"input"`
}

type updatePasswordAction struct {
	service    *catoclient.Service
	httpClient *http.Client
	userAgent  string
}

func NewAction(version string) action.Action {
	return &updatePasswordAction{
		userAgent:  "cato-terraform-" + version,
		httpClient: &http.Client{},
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
			"socket_ref": schema.SingleNestedAttribute{
				Required:            true,
				MarkdownDescription: "Reference to a connected Socket in the configured account.",
				Attributes: map[string]schema.Attribute{
					"by": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Reference kind. Use `ID` or `NAME`.",
						Validators: []validator.String{
							stringvalidator.OneOf(string(cato_models.ObjectRefByID), string(cato_models.ObjectRefByName)),
						},
					},
					"input": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Socket ID or exact name, matching `by`. The API rejects ambiguous names.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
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
	var socketRef types.Object
	refPath := path.Root("socket_ref")
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, refPath, &socketRef)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if socketRef.IsNull() || socketRef.IsUnknown() {
		resp.Diagnostics.AddAttributeError(refPath, "Socket Reference Is Required", "Supply a known Socket reference.")
		return
	}
	var selector socketReference
	resp.Diagnostics.Append(socketRef.As(ctx, &selector, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	by := cato_models.ObjectRefBy(selector.By.ValueString())
	if !by.IsValid() {
		resp.Diagnostics.AddAttributeError(refPath.AtName("by"), "Invalid Socket Reference Kind", "Supply ID or NAME.")
		return
	}
	input := selector.Input.ValueString()
	if strings.TrimSpace(input) == "" {
		resp.Diagnostics.AddAttributeError(refPath.AtName("input"),
			"Socket Reference Input Is Required", "Supply a known Socket ID or exact name.")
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

	if err := a.updatePassword(ctx, &cato_models.SocketRefInput{By: by, Input: input}, currentPassword, newPassword); err != nil {
		if errors.Is(err, cato.ErrSocketPasswordStatusPersistenceFailed) {
			resp.Diagnostics.AddError("Socket WebUI Password Changed but Status Was Not Saved", err.Error())
			return
		}
		resp.Diagnostics.AddError("Unable to Update Socket WebUI Password", err.Error())
	}
}
