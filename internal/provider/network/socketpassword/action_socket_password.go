package socketpassword

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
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
var _ action.ActionWithConfigValidators = &updatePasswordAction{}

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
			"socket_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "ID of the connected Socket in the configured account. Specify exactly one of `socket_id` and `socket_ref`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"socket_ref": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Reference to a connected Socket in the configured account. Specify exactly one of `socket_id` and `socket_ref`.",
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

func (a *updatePasswordAction) ConfigValidators(_ context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{
		actionvalidator.ExactlyOneOf(path.MatchRoot("socket_id"), path.MatchRoot("socket_ref")),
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
	var socketRef types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("socket_id"), &socketID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("socket_ref"), &socketRef)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if socketID.IsNull() == socketRef.IsNull() {
		resp.Diagnostics.AddError("Specify One Socket Selector", "Set exactly one of socket_id and socket_ref.")
		return
	}
	by := cato_models.ObjectRefByID
	input := socketID.ValueString()
	if !socketRef.IsNull() {
		if socketRef.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("socket_ref"), "Socket Reference Is Unknown", "Supply a known Socket reference.")
			return
		}
		var selector socketReference
		resp.Diagnostics.Append(socketRef.As(ctx, &selector, basetypes.ObjectAsOptions{})...)
		if resp.Diagnostics.HasError() {
			return
		}
		by = cato_models.ObjectRefBy(selector.By.ValueString())
		if !by.IsValid() {
			resp.Diagnostics.AddAttributeError(path.Root("socket_ref").AtName("by"), "Invalid Socket Reference Kind", "Supply ID or NAME.")
			return
		}
		input = selector.Input.ValueString()
		if strings.TrimSpace(input) == "" {
			resp.Diagnostics.AddAttributeError(path.Root("socket_ref").AtName("input"),
				"Socket Reference Input Is Required", "Supply a known Socket ID or exact name.")
			return
		}
	} else if strings.TrimSpace(input) == "" {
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

	if err := a.updatePassword(ctx, &cato_models.SocketRefInput{By: by, Input: input}, currentPassword, newPassword); err != nil {
		resp.Diagnostics.AddError("Unable to Update Socket WebUI Password", err.Error())
	}
}
