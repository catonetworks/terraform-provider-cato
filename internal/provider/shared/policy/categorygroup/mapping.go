package categorygroup

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/apperror"
	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/idname"
)

type mappingItem = cato.GroupsCustomCategoryToGroupsMapping_Groups_CustomCategoryToGroupsMapping_Items

type Mapping []*mappingItem

type Client interface {
	GroupsCustomCategoryToGroupsMapping(
		context.Context, string, cato_models.PagingInput, ...clientv2.RequestInterceptor,
	) (*cato.GroupsCustomCategoryToGroupsMapping, error)
}

// Load returns a nil mapping when the query is unavailable on the account.
func Load(ctx context.Context, api Client, accountID string, diags *diag.Diagnostics) Mapping {
	const pageSize = 100
	mapping := make(Mapping, 0)
	for from := int64(0); ; from += pageSize {
		result, err := api.GroupsCustomCategoryToGroupsMapping(ctx, accountID, cato_models.PagingInput{From: from, Limit: pageSize})
		if from == 0 && MatchesSchemaError(err, `Cannot query field "customCategoryToGroupsMapping" on type "GroupsQueries".`) {
			return nil
		}
		if err != nil {
			diags.AddError("Cannot query custom category to group mapping", err.Error())
			return nil
		}
		items := result.GetGroups().GetCustomCategoryToGroupsMapping().GetItems()
		mapping = append(mapping, items...)
		if len(items) < pageSize {
			return mapping
		}
	}
}

// MatchesSchemaError accepts GraphQL validation errors returned with HTTP 400 as well as HTTP 200.
func MatchesSchemaError(err error, message string) bool {
	var response *clientv2.ErrorResponse
	if errors.As(err, &response) && response.NetworkError != nil && response.NetworkError.Code == http.StatusBadRequest {
		err = &clientv2.ErrorResponse{GqlErrors: response.GqlErrors}
	}
	return apperror.MatchesGraphQLMessages(err, message)
}

func Application(rule types.Object) types.Object {
	app, _ := rule.Attributes()["application"].(types.Object)
	return app
}

func HasReferences(app types.Object, field string) bool {
	set, _ := app.Attributes()[field].(types.Set)
	return len(set.Elements()) > 0
}

func RuleHasReferences(rule types.Object, field string) bool {
	if HasReferences(Application(rule), field) {
		return true
	}
	exceptions, _ := rule.Attributes()["exceptions"].(types.Set)
	for _, item := range exceptions.Elements() {
		exception := item.(types.Object)
		if HasReferences(Application(exception), field) {
			return true
		}
	}
	return false
}

func ExceptionApplication(rule types.Object, name string) types.Object {
	exceptions, _ := rule.Attributes()["exceptions"].(types.Set)
	for _, item := range exceptions.Elements() {
		exception := item.(types.Object)
		current, _ := exception.Attributes()["name"].(types.String)
		if current.ValueString() == name {
			return Application(exception)
		}
	}
	return types.Object{}
}

func ForMutation(ctx context.Context, api Client, accountID string, rule, priorRule types.Object, diags *diag.Diagnostics) Mapping {
	app := Application(rule)
	clearsPriorCategories := !HasReferences(app, "group") && HasReferences(Application(priorRule), "custom_category")
	if RuleHasReferences(rule, "custom_category") || clearsPriorCategories {
		return Load(ctx, api, accountID, diags)
	}
	return nil
}

func ForRead(ctx context.Context, api Client, accountID string, rule types.Object, diags *diag.Diagnostics) Mapping {
	if RuleHasReferences(rule, "custom_category") {
		return Load(ctx, api, accountID, diags)
	}
	return nil
}

// MutationReferences resolves configured groups and rewrites legacy categories
// to their mapped group references on accounts with the mapping. An empty
// non-nil group slice clears a previously managed application group collection.
func (m Mapping) MutationReferences(
	ctx context.Context,
	configuredCategories, configuredGroups types.Set,
	prior types.Object,
	field string,
	diags *diag.Diagnostics,
) ([]*cato_models.CustomCategoryRefInput, []*cato_models.GroupRefInput) {
	categories := idname.PrepareIDNameSet[cato_models.CustomCategoryRefInput](ctx, configuredCategories, diags)
	if m != nil && len(categories) > 0 {
		return nil, m.GroupInputs(categories, field, diags)
	}
	groups := idname.PrepareIDNameSet[cato_models.GroupRefInput](ctx, configuredGroups, diags)
	if len(categories) == 0 && (len(groups) > 0 || !m.ClearsLegacyCategories(prior)) {
		categories = nil
	}
	if len(groups) == 0 && !m.ClearsGroups(prior) {
		groups = nil
	}
	return categories, groups
}

func (m Mapping) GroupInputs(
	categories []*cato_models.CustomCategoryRefInput, field string, diags *diag.Diagnostics,
) []*cato_models.GroupRefInput {
	groups := make([]*cato_models.GroupRefInput, 0, len(categories))
	seen := make(map[string]bool, len(categories))
	for _, ref := range categories {
		match := m.findGroup(ref)
		if match == nil {
			diags.AddError("Cannot map custom category to a group",
				fmt.Sprintf("No unique available group was found for %s with %s %q.", field, ref.By, ref.Input))
			continue
		}
		id := match.GetGroupID()
		if seen[id] {
			continue
		}
		seen[id] = true
		group := &cato_models.GroupRefInput{By: cato_models.ObjectRefByID, Input: id}
		if name := match.GetGroupName(); ref.By == cato_models.ObjectRefByName && name != nil && *name != "" {
			group.By, group.Input = cato_models.ObjectRefByName, *name
		}
		groups = append(groups, group)
	}
	return groups
}

func (m Mapping) findGroup(ref *cato_models.CustomCategoryRefInput) *mappingItem {
	var match *mappingItem
	for _, item := range m {
		if !item.GetGroupAvailable() || item.GetGroupID() == "" {
			continue
		}
		if ref.By == cato_models.ObjectRefByID && ref.Input == item.GetCustomCategoryID() ||
			ref.By == cato_models.ObjectRefByName && ref.Input == item.GetCustomCategoryName() {
			if match != nil && (match.GetGroupID() != item.GetGroupID() || match.GetCustomCategoryID() != item.GetCustomCategoryID()) {
				return nil
			}
			match = item
		}
	}
	return match
}

// StateReferences resolves group-backed categories and exposes their group
// references alongside categories the API still reports directly.
func (m Mapping) StateReferences(
	ctx context.Context, priorCategories, categories, groups types.Set, diags *diag.Diagnostics,
) (categorySet, groupSet, mappedGroups types.Set) {
	if m == nil || len(priorCategories.Elements()) == 0 {
		return categories, groups, types.SetNull(idname.RefObjectType)
	}
	categorySet, groupSet = m.restoreCategories(ctx, priorCategories, categories, groups, diags)
	mappedGroups = m.mappedGroups(ctx, categorySet, groups, diags)
	return categorySet, groupSet, mappedGroups
}

func (m Mapping) mappedGroups(ctx context.Context, categories, groups types.Set, diags *diag.Diagnostics) types.Set {
	groupNames := make(map[string]types.String, len(groups.Elements()))
	for _, value := range groups.Elements() {
		groupNames[refID(value)] = value.(types.Object).Attributes()["name"].(types.String)
	}
	refs := make([]idname.Ref, 0, len(categories.Elements()))
	seen := make(map[string]bool, len(categories.Elements()))
	for _, value := range categories.Elements() {
		ref := categoryReference(value)
		if ref == nil {
			continue
		}
		match := m.findGroup(ref)
		if match == nil || seen[match.GetGroupID()] {
			continue
		}
		id := match.GetGroupID()
		name := groupNames[id]
		if mappedName := match.GetGroupName(); name.ValueString() == "" && mappedName != nil {
			name = types.StringValue(*mappedName)
		}
		refs = append(refs, idname.Ref{ID: types.StringValue(id), Name: name})
		seen[id] = true
	}
	set, setDiags := types.SetValueFrom(ctx, idname.RefObjectType, refs)
	diags.Append(setDiags...)
	return set
}

// restoreCategories preserves legacy category references in the blocks that used
// them. Imported rules and blocks configured with groups keep the API groups.
func (m Mapping) restoreCategories(
	ctx context.Context, priorCategories, categories, groups types.Set, diags *diag.Diagnostics,
) (categorySet, groupSet types.Set) {
	if len(groups.Elements()) == 0 {
		return categories, groups
	}

	// Group IDs can represent multiple categories. Only restore categories
	// that this block previously selected and that still match a returned group.
	priorByGroup := make(map[string][]*mappingItem)
	for _, prior := range priorCategories.Elements() {
		if ref := categoryReference(prior); ref != nil {
			if match := m.findGroup(ref); match != nil {
				id := match.GetGroupID()
				priorByGroup[id] = append(priorByGroup[id], match)
			}
		}
	}
	categoryValues := categories.Elements()
	categoryIDs := make(map[string]bool, len(categoryValues))
	for _, value := range categoryValues {
		categoryIDs[refID(value)] = true
	}
	var groupValues []attr.Value
	for _, group := range groups.Elements() {
		matches := priorByGroup[refID(group)]
		if len(matches) == 0 {
			groupValues = append(groupValues, group)
			continue
		}
		for _, match := range matches {
			if id := match.GetCustomCategoryID(); !categoryIDs[id] {
				value, valueDiags := types.ObjectValueFrom(ctx, idname.RefAttrTypes, idname.Ref{
					ID: types.StringValue(id), Name: types.StringValue(match.GetCustomCategoryName()),
				})
				diags.Append(valueDiags...)
				categoryValues = append(categoryValues, value)
				categoryIDs[id] = true
			}
		}
	}

	categorySet, categoryDiags := types.SetValue(idname.RefObjectType, categoryValues)
	groupSet, groupDiags := types.SetValue(idname.RefObjectType, groupValues)
	diags.Append(categoryDiags...)
	diags.Append(groupDiags...)
	return categorySet, groupSet
}

func categoryReference(value attr.Value) *cato_models.CustomCategoryRefInput {
	attrs := value.(types.Object).Attributes()
	if id, ok := attrs["id"].(types.String); ok && id.ValueString() != "" {
		return &cato_models.CustomCategoryRefInput{By: cato_models.ObjectRefByID, Input: id.ValueString()}
	}
	if name, ok := attrs["name"].(types.String); ok && name.ValueString() != "" {
		return &cato_models.CustomCategoryRefInput{By: cato_models.ObjectRefByName, Input: name.ValueString()}
	}
	return nil
}

func refID(value attr.Value) string {
	return value.(types.Object).Attributes()["id"].(types.String).ValueString()
}

func (m Mapping) ClearsGroups(prior types.Object) bool {
	return HasReferences(prior, "group") || m != nil && HasReferences(prior, "custom_category")
}

func (m Mapping) ClearsLegacyCategories(prior types.Object) bool {
	return m == nil && HasReferences(prior, "custom_category") && !HasReferences(prior, "mapped_groups")
}

func (m Mapping) ApplicationState(
	ctx context.Context, shape map[string]attr.Type, prior types.Object, groups types.Set,
	attrs map[string]attr.Value,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	if _, ok := shape["group"]; ok {
		priorCategories, _ := prior.Attributes()["custom_category"].(types.Set)
		attrs["custom_category"], attrs["group"], attrs["mapped_groups"] = m.StateReferences(
			ctx, priorCategories, attrs["custom_category"].(types.Set), groups, &diags,
		)
	}
	obj, objDiags := types.ObjectValue(shape, attrs)
	diags.Append(objDiags...)
	return obj, diags
}
