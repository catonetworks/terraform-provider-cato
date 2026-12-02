package ifpolicy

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

const policyID = "internet_firewall"

var (
	_ resource.Resource                = &internetFirewallPolicyResource{}
	_ resource.ResourceWithConfigure   = &internetFirewallPolicyResource{}
	_ resource.ResourceWithImportState = &internetFirewallPolicyResource{}
)

func NewInternetFirewallPolicyResource() resource.Resource {
	return &internetFirewallPolicyResource{}
}

type internetFirewallPolicyResource struct {
	client *catoclient.Service

	apiClient ResourceClient
}

func (r *internetFirewallPolicyResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_internet_firewall_policy"
}

func (r *internetFirewallPolicyResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	_ *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}
	r.client = req.ProviderData.(*catoclient.Service)
}

func (r *internetFirewallPolicyResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	if req.ID != policyID {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Use the fixed import ID %q for this policy.", policyID))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("enabled"), false)...)
}

func (r *internetFirewallPolicyResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan InternetFirewallPolicyModel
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

func (r *internetFirewallPolicyResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	st, err := r.readState(ctx)
	if err != nil {
		resp.Diagnostics.AddError("read policy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

func (r *internetFirewallPolicyResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var plan InternetFirewallPolicyModel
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

func (r *internetFirewallPolicyResource) Delete(ctx context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	tflog.Warn(ctx, "cato_internet_firewall_policy delete is a no-op; policy always exists")
}

func (r *internetFirewallPolicyResource) updatePolicy(
	ctx context.Context,
	plan InternetFirewallPolicyModel,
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
	res, err := r.resourceAPI().PolicyInternetFirewallUpdatePolicy(ctx, in, r.client.AccountId)
	if err != nil {
		diags.AddError("PolicyInternetFirewallUpdatePolicy", err.Error())
		return diags
	}
	up := res.GetPolicy().GetInternetFirewall().GetUpdatePolicy()
	if err := sharedpolicy.MutationResult(up.GetStatus(), up.GetErrors()); err != nil {
		diags.AddError("Policy update failed", err.Error())
	}

	// updatePolicy writes the live policy. Publishing separately can commit an existing draft.
	return diags
}

func (r *internetFirewallPolicyResource) readState(ctx context.Context) (InternetFirewallPolicyModel, error) {
	published, err := r.readPolicy(ctx, cato_models.PolicyRevisionTypePublic)
	if err != nil {
		return InternetFirewallPolicyModel{}, err
	}
	draft, err := r.readPolicy(ctx, cato_models.PolicyRevisionTypePrivate)
	if err != nil {
		return InternetFirewallPolicyModel{}, err
	}
	return convertReadState(published, draft), nil
}

func (r *internetFirewallPolicyResource) readPolicy(
	ctx context.Context,
	revisionType cato_models.PolicyRevisionType,
) (*cato_go_sdk.InternetFirewallPolicy_Policy_InternetFirewall_Policy, error) {
	body, err := r.resourceAPI().InternetFirewallPolicy(ctx, r.client.AccountId, revisionType)
	if err != nil {
		return nil, fmt.Errorf("read %s policy: %w", revisionType, err)
	}
	pol := body.GetPolicy().GetInternetFirewall().GetPolicy()
	if pol == nil {
		return nil, fmt.Errorf("%s policy read did not return a policy", revisionType)
	}
	return pol, nil
}
