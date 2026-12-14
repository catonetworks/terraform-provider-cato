package groupmembers

import (
	"slices"
	"strings"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

func SupportedMemberTypes() []string {
	memberTypes := utils.ToStrings(cato_models.AllGroupMemberRefType)
	slices.Sort(memberTypes)
	return memberTypes
}

func MemberTypeDescription() string {
	return "Member type: " + strings.Join(SupportedMemberTypes(), ", ")
}

// MemberReference uses the literal name for domains and FQDNs, including when
// the API has populated a generated ID in Terraform state.
func MemberReference(member Member, diagnostics *diag.Diagnostics) *cato_models.GroupMemberRefTypedInput {
	memberType := cato_models.GroupMemberRefType(member.Type.ValueString())
	switch {
	case memberType != cato_models.GroupMemberRefTypeDomain && memberType != cato_models.GroupMemberRefTypeFqdn && member.ID.ValueString() != "":
		return &cato_models.GroupMemberRefTypedInput{Type: memberType, By: cato_models.ObjectRefByID, Input: member.ID.ValueString()}
	case member.Name.ValueString() != "":
		return &cato_models.GroupMemberRefTypedInput{Type: memberType, By: cato_models.ObjectRefByName, Input: member.Name.ValueString()}
	case memberType == cato_models.GroupMemberRefTypeDomain || memberType == cato_models.GroupMemberRefTypeFqdn:
		diagnostics.AddError("Invalid member configuration", "DOMAIN and FQDN members require a value in 'name'.")
	default:
		diagnostics.AddError("Invalid member configuration", "Each member must specify either 'id' or 'name'")
	}
	return nil
}
