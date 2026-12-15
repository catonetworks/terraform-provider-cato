package categorygroup

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestGroupClearsMatchUnnamedExceptionsIndividually(t *testing.T) {
	t.Parallel()
	refType := types.SetType{ElemType: idname.RefObjectType}
	criteriaType := types.ObjectType{AttrTypes: map[string]attr.Type{
		"custom_category": refType, "mapped_groups": refType, "group": refType,
	}}
	exceptionType := types.ObjectType{AttrTypes: map[string]attr.Type{
		"name": types.StringType, "application": criteriaType,
	}}
	exception := func(name types.String, category, group string) types.Object {
		mapped := types.SetNull(idname.RefObjectType)
		if group != "" {
			mapped = testReferences(t, testReference(group, group))
		}
		return types.ObjectValueMust(exceptionType.AttrTypes, map[string]attr.Value{
			"name": name,
			"application": types.ObjectValueMust(criteriaType.AttrTypes, map[string]attr.Value{
				"custom_category": testReferences(t, testReference(category, category)),
				"mapped_groups":   mapped,
				"group":           types.SetNull(idname.RefObjectType),
			}),
		})
	}
	rule := func(exceptions ...attr.Value) types.Object {
		return types.ObjectValueMust(map[string]attr.Type{
			"id": types.StringType, "exceptions": types.SetType{ElemType: exceptionType},
		}, map[string]attr.Value{
			"id": types.StringValue("rule-123"), "exceptions": types.SetValueMust(exceptionType, exceptions),
		})
	}
	plan := rule(exception(types.StringNull(), "category-b", ""), exception(types.StringNull(), "category-a", ""))
	prior := rule(exception(types.StringValue("API name A"), "category-a", "group-a"),
		exception(types.StringValue("API name B"), "category-b", "group-b"))
	var mapping Mapping
	clears := mapping.GroupsToClear(plan, prior, "application", func(id string) AppliedGroups {
		require.Equal(t, "rule-123", id)
		return AppliedGroups{Exceptions: map[string][]string{"API name B": {"group-b"}}}
	})
	require.Equal(t, map[int]ReferenceClear{0: {Group: true}}, clears.Exceptions)
}
