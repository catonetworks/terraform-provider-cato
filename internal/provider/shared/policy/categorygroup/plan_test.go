package categorygroup

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestMappedGroupPlanModifier(t *testing.T) {
	t.Parallel()
	refType := types.SetType{ElemType: idname.RefObjectType}
	shape := map[string]attr.Type{"custom_category": refType, "mapped_groups": refType}
	object := func(categories, groups types.Set) types.Object {
		return types.ObjectValueMust(shape, map[string]attr.Value{"custom_category": categories, "mapped_groups": groups})
	}
	priorCategories := testReferences(t, testReference("cat", "Category"), testReference("other", "Other Category"))
	priorGroups := testReferences(t, testReference("group", "Group"), testReference("group2", "Other Group"))
	unknown := types.SetUnknown(idname.RefObjectType)
	for _, tc := range []struct {
		name      string
		requested types.Set
		want      types.Set
	}{
		{
			name: "same selectors with only configured IDs and names",
			requested: testReferences(t, idname.Ref{ID: types.StringValue("cat")},
				idname.Ref{Name: types.StringValue("Other Category")}),
			want: priorGroups,
		},
		{
			name: "changed selector",
			requested: testReferences(t, idname.Ref{ID: types.StringValue("cat")},
				idname.Ref{Name: types.StringValue("New Category")}),
			want: unknown,
		},
		{name: "unknown selector", requested: unknown, want: unknown},
		{name: "removed selectors", requested: types.SetNull(idname.RefObjectType), want: unknown},
		{
			name: "two selectors for the same category",
			requested: testReferences(t, idname.Ref{ID: types.StringValue("cat")},
				idname.Ref{Name: types.StringValue("Category")}),
			want: unknown,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := object(tc.requested, unknown)
			response := planmodifier.ObjectResponse{PlanValue: plan}
			MappedGroupsPlanModifier().PlanModifyObject(t.Context(), planmodifier.ObjectRequest{
				ConfigValue: object(tc.requested, types.SetNull(idname.RefObjectType)),
				PlanValue:   plan,
				StateValue:  object(priorCategories, priorGroups),
			}, &response)
			require.Empty(t, response.Diagnostics)
			require.Equal(t, tc.want, response.PlanValue.Attributes()["mapped_groups"])
		})
	}
}
