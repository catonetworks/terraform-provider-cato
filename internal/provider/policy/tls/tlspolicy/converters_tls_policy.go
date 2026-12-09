package tlspolicy

import (
	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	types "github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/timetypes"
)

// convertUpdatePolicyValues converts between the Terraform model and SDK values.
func convertUpdatePolicyValues(
	plan TLSInspectPolicyModel,
) (resultIn cato_models.TLSInspectPolicyUpdateInput) {
	st := cato_models.PolicyToggleStateDisabled
	if plan.Enabled.ValueBool() {
		st = cato_models.PolicyToggleStateEnabled
	}
	resultIn = cato_models.TLSInspectPolicyUpdateInput{
		State: &st,
	}
	return resultIn
}

// convertReadState merges published settings with the active draft metadata.
func convertReadState(published, draft *cato_go_sdk.Tlsinspectpolicy_Policy_TLSInspect_Policy) TLSInspectPolicyModel {
	out := TLSInspectPolicyModel{
		ID:      types.StringValue(policyID),
		Enabled: types.BoolValue(published.GetEnabled()),
	}
	if audit := published.GetAudit(); audit != nil {
		out.PublishedTime = timetypes.NewValue(audit.GetPublishedTime())
		out.PublishedBy = types.StringValue(audit.GetPublishedBy())
	}
	if revision := draft.GetRevision(); revision != nil {
		out.RevisionID = types.StringValue(revision.GetID())
		out.RevisionName = types.StringValue(revision.GetName())
	}
	return out
}
