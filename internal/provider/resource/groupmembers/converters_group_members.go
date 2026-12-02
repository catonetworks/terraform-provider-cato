package groupmembers

import (
	"context"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	diag "github.com/hashicorp/terraform-plugin-framework/diag"
	types "github.com/hashicorp/terraform-plugin-framework/types"

	groupmembers "github.com/catonetworks/terraform-provider-cato/internal/provider/shared/groupmembers"
)

// convertCreateInput converts between the Terraform model and SDK values.
func convertCreateInput(
	ctx context.Context,
	plan *Members,
	priorDiags *diag.Diagnostics,
	groupID string,
	diagnostics *diag.Diagnostics,
) (resultInput cato_models.UpdateGroupInput) {
	diags := *priorDiags
	defer func() { *priorDiags = diags }()
	plan.ID = types.StringValue(groupID)

	// Convert members from Terraform set to SDK input
	var members []*cato_models.GroupMemberRefTypedInput
	if !plan.Members.IsNull() && !plan.Members.IsUnknown() {
		var membersList []groupmembers.Member
		diags = plan.Members.ElementsAs(ctx, &membersList, false)
		diagnostics.Append(diags...)
		if diagnostics.HasError() {
			return resultInput
		}

		for _, member := range membersList {
			ref := groupmembers.MemberReference(member, diagnostics)
			if diagnostics.HasError() {
				return resultInput
			}
			members = append(members, ref)
		}
	}

	// setting input
	groupRef := &cato_models.GroupRefInput{
		By:    cato_models.ObjectRefByID,
		Input: plan.ID.ValueString(),
	}

	resultInput = cato_models.UpdateGroupInput{
		Group:        groupRef,
		MembersToAdd: members,
	}
	return resultInput
}

// convertUpdateInput converts between the Terraform model and SDK values.
func convertUpdateInput(
	ctx context.Context,
	plan *Members,
	priorDiags *diag.Diagnostics,
	state Members,
	groupID string,
	diagnostics *diag.Diagnostics,
) (
	resultMembersToAdd []*cato_models.GroupMemberRefTypedInput,
	resultMembersToRemove []*cato_models.GroupMemberRefTypedInput,
) {
	diags := *priorDiags
	defer func() { *priorDiags = diags }()
	plan.ID = types.StringValue(groupID)

	// Get current state members
	var stateMembersList []groupmembers.Member
	if !state.Members.IsNull() && !state.Members.IsUnknown() {
		diags = state.Members.ElementsAs(ctx, &stateMembersList, false)
		diagnostics.Append(diags...)
		if diagnostics.HasError() {
			return resultMembersToAdd, resultMembersToRemove
		}
	}

	// Get planned members
	var planMembersList []groupmembers.Member
	if !plan.Members.IsNull() && !plan.Members.IsUnknown() {
		diags = plan.Members.ElementsAs(ctx, &planMembersList, false)
		diagnostics.Append(diags...)
		if diagnostics.HasError() {
			return resultMembersToAdd, resultMembersToRemove
		}
	}

	// Index state by its canonical reference and by name so name-only
	// configuration still matches members with computed IDs in state.
	stateRefs := make(map[cato_models.GroupMemberRefTypedInput]*cato_models.GroupMemberRefTypedInput)
	unmatched := make(map[cato_models.GroupMemberRefTypedInput]struct{})
	for _, member := range stateMembersList {
		ref := groupmembers.MemberReference(member, diagnostics)
		if diagnostics.HasError() {
			return nil, nil
		}
		stateRefs[*ref] = ref
		unmatched[*ref] = struct{}{}
		if name := member.Name.ValueString(); ref.By == cato_models.ObjectRefByID && name != "" {
			stateRefs[cato_models.GroupMemberRefTypedInput{Type: ref.Type, By: cato_models.ObjectRefByName, Input: name}] = ref
		}
	}

	for _, member := range planMembersList {
		ref := groupmembers.MemberReference(member, diagnostics)
		if diagnostics.HasError() {
			return nil, nil
		}
		if current := stateRefs[*ref]; current != nil {
			delete(unmatched, *current)
		} else {
			resultMembersToAdd = append(resultMembersToAdd, ref)
		}
	}
	for ref := range unmatched {
		resultMembersToRemove = append(resultMembersToRemove, &ref)
	}
	return resultMembersToAdd, resultMembersToRemove
}

// convertUpdateInput2 converts between the Terraform model and SDK values.
func convertUpdateInput2(
	plan Members,
	membersToAdd []*cato_models.GroupMemberRefTypedInput,
	membersToRemove []*cato_models.GroupMemberRefTypedInput,
) (resultInput cato_models.UpdateGroupInput) {
	groupRef := &cato_models.GroupRefInput{
		By:    cato_models.ObjectRefByID,
		Input: plan.ID.ValueString(),
	}

	resultInput = cato_models.UpdateGroupInput{
		Group:           groupRef,
		MembersToAdd:    membersToAdd,
		MembersToRemove: membersToRemove,
	}
	return resultInput
}

// convertDeleteInput converts between the Terraform model and SDK values.
func convertDeleteInput(
	ctx context.Context,
	state Members,
	priorDiags *diag.Diagnostics,
	diagnostics *diag.Diagnostics,
) (resultMembersToRemove []*cato_models.GroupMemberRefTypedInput) {
	diags := *priorDiags
	defer func() { *priorDiags = diags }()

	if !state.Members.IsNull() && !state.Members.IsUnknown() {
		var membersList []groupmembers.Member
		diags = state.Members.ElementsAs(ctx, &membersList, false)
		diagnostics.Append(diags...)
		if diagnostics.HasError() {
			return resultMembersToRemove
		}

		for _, member := range membersList {
			ref := groupmembers.MemberReference(member, diagnostics)
			if diagnostics.HasError() {
				return resultMembersToRemove
			}
			resultMembersToRemove = append(resultMembersToRemove, ref)
		}
	}
	return resultMembersToRemove
}

// convertDeleteValues converts between the Terraform model and SDK values.
func convertDeleteValues(
	state Members,
	membersToRemove []*cato_models.GroupMemberRefTypedInput,
) (resultInput cato_models.UpdateGroupInput) {
	groupRef := &cato_models.GroupRefInput{
		By:    cato_models.ObjectRefByID,
		Input: state.ID.ValueString(),
	}

	resultInput = cato_models.UpdateGroupInput{
		Group:           groupRef,
		MembersToRemove: membersToRemove,
	}
	return resultInput
}

// convertHydrateGroupMembersStateValues converts between the Terraform model and SDK values.
func convertHydrateGroupMembersStateValues(
	groupID string,
	groupName string,
) (
	resultState Members,
	resultGroupRef cato_models.GroupRefInput,
	resultGroupMembersListInput cato_models.GroupMembersListInput,
) {
	resultState.ID = types.StringValue(groupID)
	resultState.GroupName = types.StringValue(groupName)

	// Read group members using GroupsMembers
	resultGroupRef = cato_models.GroupRefInput{
		By:    cato_models.ObjectRefByID,
		Input: groupID,
	}

	resultGroupMembersListInput = cato_models.GroupMembersListInput{
		Filter: []*cato_models.GroupMembersListFilterInput{},
		Paging: &cato_models.PagingInput{
			Limit: 1000,
			From:  0,
		},
		Sort: &cato_models.GroupMembersListSortInput{},
	}
	return resultState, resultGroupRef, resultGroupMembersListInput
}

// convertHydrateGroupMembersStateValues2 converts between the Terraform model and SDK values.
func convertHydrateGroupMembersStateValues2(
	ctx context.Context,
	planMembers types.Set,
	originalPlanMembersList *[]groupmembers.Member,
) (resultDiags diag.Diagnostics) {
	planMembersList := *originalPlanMembersList
	defer func() { *originalPlanMembersList = planMembersList }()

	resultDiags = planMembers.ElementsAs(ctx, &planMembersList, false)
	return resultDiags
}
