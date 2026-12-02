package socketlanpolicy

import (
	"context"
	"fmt"

	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	diag "github.com/hashicorp/terraform-plugin-framework/diag"
	path "github.com/hashicorp/terraform-plugin-framework/path"
	resource "github.com/hashicorp/terraform-plugin-framework/resource"
	tflog "github.com/hashicorp/terraform-plugin-log/tflog"

	catoclient "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/catoclient"
	sharedpolicy "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy"
)

const policyID = "socket_lan"

var (
	_ resource.Resource                = &socketLanPolicyResource{}
	_ resource.ResourceWithConfigure   = &socketLanPolicyResource{}
	_ resource.ResourceWithImportState = &socketLanPolicyResource{}
)

func NewSocketLanPolicyResource() resource.Resource {
	return &socketLanPolicyResource{}
}

type socketLanPolicyResource struct {
	client *catoclient.Service

	apiClient ResourceClient
}

func (r *socketLanPolicyResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_socket_lan_policy"
}

func (r *socketLanPolicyResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	_ *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}
	r.client = req.ProviderData.(*catoclient.Service)
}

func (r *socketLanPolicyResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	if req.ID != policyID {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Use the fixed import ID %q for this policy.", policyID))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("enabled"), false)...)
}

func (r *socketLanPolicyResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan PolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.updatePolicy(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	st, err := r.readState(ctx)
	if err != nil {
		resp.Diagnostics.AddError("read policy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

func (r *socketLanPolicyResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	st, err := r.readState(ctx)
	if err != nil {
		resp.Diagnostics.AddError("read policy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

func (r *socketLanPolicyResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var plan PolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.updatePolicy(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	st, err := r.readState(ctx)
	if err != nil {
		resp.Diagnostics.AddError("read policy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

func (r *socketLanPolicyResource) Delete(ctx context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	tflog.Warn(ctx, "cato_socket_lan_policy delete is a no-op; policy always exists")
}

func (r *socketLanPolicyResource) updatePolicy(
	ctx context.Context,
	plan PolicyModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	if plan.Enabled.IsNull() || plan.Enabled.IsUnknown() {
		diags.AddAttributeError(
			path.Root("enabled"),
			"Unknown policy state",
			"The enabled value must be known before applying the policy toggle.",
		)
		return diags
	}
	in := convertUpdatePolicyValues(plan)
	res, err := r.resourceAPI().PolicySocketLanUpdatePolicy(ctx, in, r.client.AccountId)
	if err != nil {
		diags.AddError("PolicySocketLanUpdatePolicy", err.Error())
		return diags
	}
	up := res.GetPolicy().GetSocketLan().GetUpdatePolicy()
	if err := sharedpolicy.MutationResult(up.GetStatus(), up.GetErrors()); err != nil {
		diags.AddError("Policy update failed", err.Error())
	}

	// updatePolicy writes the live policy. Publishing separately can commit an existing draft.
	return diags
}

func (r *socketLanPolicyResource) readState(ctx context.Context) (PolicyModel, error) {
	published, err := r.readPolicy(ctx, cato_models.PolicyRevisionTypePublic)
	if err != nil {
		return PolicyModel{}, err
	}
	draft, err := r.readPolicy(ctx, cato_models.PolicyRevisionTypePrivate)
	if err != nil {
		return PolicyModel{}, err
	}
	return convertReadState(published, draft), nil
}

func (r *socketLanPolicyResource) readPolicy(
	ctx context.Context,
	revisionType cato_models.PolicyRevisionType,
) (*cato_go_sdk.PolicySocketLanPolicy_Policy_SocketLan_Policy, error) {
	body, err := r.resourceAPI().PolicySocketLanPolicy(ctx, r.client.AccountId, revisionType)
	if err != nil {
		return nil, fmt.Errorf("read %s policy: %w", revisionType, err)
	}
	pol := body.GetPolicy().GetSocketLan().GetPolicy()
	if pol == nil {
		return nil, fmt.Errorf("%s policy read did not return a policy", revisionType)
	}
	return pol, nil
}
