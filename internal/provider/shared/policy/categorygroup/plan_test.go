package categorygroup

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

func TestKeepMappedGroupsOnNoOp(t *testing.T) {
	t.Parallel()
	mappedType := tftypes.Set{ElementType: tftypes.String}
	exceptionType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"category": tftypes.String, "mapped_groups": mappedType,
	}}
	exceptionsType := tftypes.Set{ElementType: exceptionType}
	ruleType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"action": tftypes.String, "exceptions": exceptionsType,
	}}
	exception := func(category string, mapping tftypes.Value) tftypes.Value {
		return tftypes.NewValue(exceptionType, map[string]tftypes.Value{
			"category": tftypes.NewValue(tftypes.String, category), "mapped_groups": mapping,
		})
	}
	rule := func(action string, exceptions ...tftypes.Value) tftypes.Value {
		return tftypes.NewValue(ruleType, map[string]tftypes.Value{
			"action": tftypes.NewValue(tftypes.String, action), "exceptions": tftypes.NewValue(exceptionsType, exceptions),
		})
	}
	unknown := tftypes.NewValue(mappedType, tftypes.UnknownValue)
	prior := rule("ALLOW",
		exception("first", tftypes.NewValue(mappedType, []tftypes.Value{tftypes.NewValue(tftypes.String, "group")})),
		exception("second", tftypes.NewValue(mappedType, []tftypes.Value{})),
	)
	for _, tc := range []struct {
		name string
		plan tftypes.Value
		noop bool
	}{
		{"only exception mapping unknown", rule("ALLOW", exception("second", unknown), exception("first", unknown)), true},
		{"policy action changed", rule("BLOCK", exception("first", unknown), exception("second", unknown)), false},
		{"exception selector changed", rule("ALLOW", exception("first", unknown), exception("third", unknown)), false},
		{"resource removed", tftypes.NewValue(ruleType, nil), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := resource.ModifyPlanResponse{Plan: tfsdk.Plan{Raw: tc.plan}}
			KeepMappedGroupsOnNoOp(resource.ModifyPlanRequest{State: tfsdk.State{Raw: prior}}, &response)
			require.False(t, response.Diagnostics.HasError())
			want := tc.plan
			if tc.noop {
				want = prior
			}
			require.True(t, response.Plan.Raw.Equal(want))
		})
	}
}

func TestEmptyMappedGroupsPlanModifier(t *testing.T) {
	t.Parallel()
	attributes := map[string]attr.Type{
		"custom_category": types.SetType{ElemType: idname.RefObjectType},
		"mapped_groups":   types.SetType{ElemType: idname.RefObjectType},
	}
	unknown := types.SetUnknown(idname.RefObjectType)
	criteria := func(categories types.Set) types.Object {
		return types.ObjectValueMust(attributes, map[string]attr.Value{
			"custom_category": categories,
			"mapped_groups":   unknown,
		})
	}
	noCategories := types.SetNull(idname.RefObjectType)
	configured := testReferences(t, testReference("cat", "Category"))
	for _, tc := range []struct {
		name   string
		config types.Object
		plan   types.Object
		want   types.Set
	}{
		{"omitted categories", criteria(noCategories), criteria(unknown), EmptyMappedGroups()},
		{"empty categories", criteria(EmptyMappedGroups()), criteria(unknown), EmptyMappedGroups()},
		{"configured category", criteria(configured), criteria(configured), unknown},
		{"unknown categories", criteria(unknown), criteria(unknown), unknown},
		{"computed criteria retaining a category", types.ObjectNull(attributes), criteria(configured), unknown},
		{"computed criteria without a category", types.ObjectNull(attributes), criteria(noCategories), EmptyMappedGroups()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := planmodifier.ObjectResponse{PlanValue: tc.plan}
			EmptyMappedGroupsPlanModifier().PlanModifyObject(t.Context(), planmodifier.ObjectRequest{
				ConfigValue: tc.config, PlanValue: tc.plan,
			}, &response)
			require.False(t, response.Diagnostics.HasError())
			require.Equal(t, tc.want, response.PlanValue.Attributes()["mapped_groups"])
		})
	}
}

func TestSameConfiguredCategories(t *testing.T) {
	t.Parallel()
	priorCategories := testReferences(t, testReference("cat", "Category"), testReference("other", "Other Category"))
	unknown := types.SetUnknown(idname.RefObjectType)
	for _, tc := range []struct {
		name      string
		requested types.Set
		want      bool
	}{
		{
			name: "same selectors with only configured IDs and names",
			requested: testReferences(t, idname.Ref{ID: types.StringValue("cat")},
				idname.Ref{Name: types.StringValue("Other Category")}),
			want: true,
		},
		{
			name: "changed selector",
			requested: testReferences(t, idname.Ref{ID: types.StringValue("cat")},
				idname.Ref{Name: types.StringValue("New Category")}),
		},
		{name: "unknown selector", requested: unknown},
		{name: "removed selectors", requested: types.SetNull(idname.RefObjectType)},
		{
			name: "two selectors for the same category",
			requested: testReferences(t, idname.Ref{ID: types.StringValue("cat")},
				idname.Ref{Name: types.StringValue("Category")}),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, SameConfiguredCategories(tc.requested, priorCategories))
		})
	}
}
