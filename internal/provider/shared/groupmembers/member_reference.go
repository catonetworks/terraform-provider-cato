package groupmembers

import (
	"slices"
	"strings"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/utils"
)

const (
	domainMemberType cato_models.GroupMemberRefType = "DOMAIN"
	fqdnMemberType   cato_models.GroupMemberRefType = "FQDN"
)

func SupportedMemberTypes() []string {
	// The public groups schema includes these values. SDK v1.2.0 predates them,
	// but its string-backed enum supports them in GraphQL requests and responses.
	memberTypes := append(utils.ToStrings(cato_models.AllGroupMemberRefType),
		"APPLICATION", "APPLICATION_CATEGORY", "CUSTOM_APPLICATION", string(domainMemberType), string(fqdnMemberType), "SERVICE",
	)
	slices.Sort(memberTypes)
	return slices.Compact(memberTypes)
}

func MemberTypeDescription() string {
	return "Member type: " + strings.Join(SupportedMemberTypes(), ", ")
}

// MemberReference uses the literal name for domains and FQDNs, including when
// the API has populated a generated ID in Terraform state.
func MemberReference(member Member, diagnostics *diag.Diagnostics) *cato_models.GroupMemberRefTypedInput {
	memberType := cato_models.GroupMemberRefType(member.Type.ValueString())
	switch {
	case memberType != domainMemberType && memberType != fqdnMemberType && member.ID.ValueString() != "":
		return &cato_models.GroupMemberRefTypedInput{Type: memberType, By: cato_models.ObjectRefByID, Input: member.ID.ValueString()}
	case member.Name.ValueString() != "":
		return &cato_models.GroupMemberRefTypedInput{Type: memberType, By: cato_models.ObjectRefByName, Input: member.Name.ValueString()}
	case memberType == domainMemberType || memberType == fqdnMemberType:
		diagnostics.AddError("Invalid member configuration", "DOMAIN and FQDN members require a value in 'name'.")
	default:
		diagnostics.AddError("Invalid member configuration", "Each member must specify either 'id' or 'name'")
	}
	return nil
}
