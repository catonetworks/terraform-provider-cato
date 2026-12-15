package categorygroup

import (
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

type groupWriteError = cato.PolicyWanFirewallAddRule_Policy_WanFirewall_AddRule_Errors

func TestRejectedMappedGroups(t *testing.T) {
	t.Parallel()
	appType := types.ObjectType{AttrTypes: map[string]attr.Type{
		"custom_category": types.SetType{ElemType: idname.RefObjectType},
		"group":           types.SetType{ElemType: idname.RefObjectType},
	}}
	ruleWith := func(field string) types.Object {
		attributes := map[string]attr.Value{"custom_category": EmptyMappedGroups(), "group": EmptyMappedGroups()}
		attributes[field] = testReferences(t, testReference("selector", "Selector"))
		return types.ObjectValueMust(map[string]attr.Type{"application": appType}, map[string]attr.Value{
			"application": types.ObjectValueMust(appType.AttrTypes, attributes),
		})
	}
	groupError := &groupWriteError{ErrorMessage: new("application.group: Application group list should be empty")}
	exceptionError := &groupWriteError{ErrorMessage: new("exceptions[0].application.group: Application group list should be empty")}
	wanNetworkError := &groupWriteError{
		ErrorCode: new("failedValidatingRule"), ErrorMessage: new("Something went wrong, couldn't validate rule"),
	}
	mapping := Mapping{{CustomCategoryID: "selector", GroupID: "group", GroupAvailable: true}}
	category := ruleWith("custom_category")
	failed := new(cato_models.PolicyMutationStatusFailure)
	for _, tc := range []struct {
		name      string
		rule      types.Object
		status    *cato_models.PolicyMutationStatus
		apiErrors []*groupWriteError
		want      bool
	}{
		{"policy rejects generated group", category, failed, []*groupWriteError{groupError}, true},
		{"groups rejected on rule and exception", category, failed, []*groupWriteError{groupError, exceptionError}, true},
		{"WAN Firewall rejects an unnamed exception group", category, failed, []*groupWriteError{{
			ErrorMessage: new("exceptions.application.group: Exception '': Application group list should be empty"),
		}}, true},
		{"exception validation without a group-specific cause", category, failed, []*groupWriteError{{
			ErrorMessage: new("exceptions.application.group: Exception '': Something went wrong, couldn't validate rule"),
		}}, false},
		{"policy rejects configured group", ruleWith("group"), failed, []*groupWriteError{groupError}, false},
		{"generic WAN Network validation failure", category, failed, []*groupWriteError{wanNetworkError}, false},
		{"unrelated group field", category, failed, []*groupWriteError{{
			ErrorMessage: new("source.group: Application group list should be empty"),
		}}, false},
		{"additional error", category, failed, []*groupWriteError{groupError, wanNetworkError}, false},
		{"no confirmed failure", category, nil, []*groupWriteError{groupError}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, RejectedMappedGroups(mapping, tc.rule, tc.status, tc.apiErrors))
		})
	}
}
