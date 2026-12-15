package validators

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/zclconf/go-cty/cty"

	"github.com/catonetworks/terraform-provider-cato/internal/provider/shared/policy/categorygroup"
)

// customCategoryMigrationValidator runs during planning because schema validators cannot read prior state.
type customCategoryMigrationValidator struct{}

// CustomCategoryMigration warns with group configuration derived from a rule's mapped categories.
func CustomCategoryMigration() planmodifier.Set {
	return customCategoryMigrationValidator{}
}

func (customCategoryMigrationValidator) Description(context.Context) string {
	return "Warn when configured custom categories can be replaced with advanced groups from state."
}

func (v customCategoryMigrationValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (customCategoryMigrationValidator) PlanModifySet(ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if req.State.Raw.IsNull() {
		return
	}
	var groupIDs categorygroup.MigrationMappings
	data, diags := req.Private.GetKey(ctx, categorygroup.MigrationMappingsKey)
	if diags.HasError() || len(data) > 0 && json.Unmarshal(data, &groupIDs) != nil {
		return
	}

	criteriaPath := req.Path.ParentPath()
	fieldStep, _ := criteriaPath.Steps().LastStep()
	field, ok := fieldStep.(path.PathStepAttributeName)
	if !ok {
		return
	}
	ownerPath := criteriaPath.ParentPath()
	ownerStep, _ := ownerPath.Steps().LastStep()
	if exceptionKey, ok := ownerStep.(path.PathStepElementKeyValue); ok {
		warnExceptionCategoryMigration(ctx, req, resp, ownerPath.ParentPath(), exceptionKey, field.String(), groupIDs)
		return
	}

	var prior types.Object
	if req.State.GetAttribute(ctx, criteriaPath, &prior).HasError() {
		return
	}
	warnCategoryMigration(req.ConfigValue, prior, req.Path, "the rule "+field.String(), groupIDs, resp)
}

func warnExceptionCategoryMigration(
	ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse,
	exceptionsPath path.Path, exceptionKey path.PathStepElementKeyValue, field string, groupIDs categorygroup.MigrationMappings,
) {
	exception := exceptionKey.Value.(types.Object)
	name := exceptionName(exception)

	// Set positions can change between configuration and state.
	var configured, prior types.Set
	if req.Config.GetAttribute(ctx, exceptionsPath, &configured).HasError() || req.State.GetAttribute(ctx, exceptionsPath, &prior).HasError() {
		return
	}
	if name.ValueString() != "" {
		if configuredException := exceptionByName(configured, name.ValueString()); !configuredException.IsNull() {
			priorCriteria := exceptionCriteria(exceptionByName(prior, name.ValueString()), field)
			location := fmt.Sprintf("the %s of exception %q", field, name.ValueString())
			warnCategoryMigration(exceptionCategories(configuredException, field), priorCriteria, exceptionsPath, location, groupIDs, resp)
			return
		}
	}

	configuredException, priorException := matchUnnamedExceptions(configured, prior, exception, field)
	if priorException.IsNull() {
		return
	}
	categoryPath := exceptionsPath.AtSetValue(configuredException).AtName(field).AtName("custom_category")
	warnCategoryMigration(exceptionCategories(configuredException, field), exceptionCriteria(priorException, field),
		categoryPath, "the "+field+" of the unnamed exception", groupIDs, resp)
}

func exceptionName(exception types.Object) types.String {
	name, _ := exception.Attributes()["name"].(types.String)
	return name
}

func exceptionByName(exceptions types.Set, name string) types.Object {
	for _, value := range exceptions.Elements() {
		exception := value.(types.Object)
		if exceptionName(exception).ValueString() == name {
			return exception
		}
	}
	return types.Object{}
}

func exceptionCriteria(exception types.Object, field string) types.Object {
	criteria, _ := exception.Attributes()[field].(types.Object)
	return criteria
}

func exceptionCategories(exception types.Object, field string) types.Set {
	categories, _ := exceptionCriteria(exception, field).Attributes()["custom_category"].(types.Set)
	return categories
}

func matchUnnamedExceptions(
	configured, prior types.Set, planned types.Object, field string,
) (configuredException, priorException types.Object) {
	plannedCategories := exceptionCategories(planned, field)
	if len(plannedCategories.Elements()) == 0 {
		return types.Object{}, types.Object{}
	}
	configuredException = uniqueException(configured, func(exception types.Object) bool {
		return exceptionName(exception).ValueString() == "" &&
			categorygroup.SameConfiguredCategories(exceptionCategories(exception, field), plannedCategories)
	})
	if configuredException.IsNull() || exceptionName(configuredException).IsUnknown() {
		return types.Object{}, types.Object{}
	}
	configuredCategories := exceptionCategories(configuredException, field)
	priorException = uniqueException(prior, func(exception types.Object) bool {
		name := exceptionName(exception)
		// An API-assigned name can appear in state. Leave explicitly named exceptions to their own configuration.
		if name.IsUnknown() || name.ValueString() != "" && !exceptionByName(configured, name.ValueString()).IsNull() {
			return false
		}
		return categorygroup.SameConfiguredCategories(configuredCategories, exceptionCategories(exception, field))
	})
	return configuredException, priorException
}

func uniqueException(exceptions types.Set, matches func(types.Object) bool) types.Object {
	var match types.Object
	for _, value := range exceptions.Elements() {
		exception := value.(types.Object)
		if !matches(exception) {
			continue
		}
		if !match.IsNull() {
			return types.Object{}
		}
		match = exception
	}
	return match
}

func warnCategoryMigration(
	configured types.Set, prior types.Object, attributePath path.Path, location string,
	groupIDs categorygroup.MigrationMappings, resp *planmodifier.SetResponse,
) {
	if len(configured.Elements()) == 0 {
		return
	}
	attrs := prior.Attributes()
	groups, _ := attrs["mapped_groups"].(types.Set)
	categories, _ := attrs["custom_category"].(types.Set)
	elements := groups.Elements()
	if len(elements) == 0 || !categorygroup.SameConfiguredCategories(configured, categories) {
		return
	}

	names := make(map[string]string, len(elements))
	for _, value := range elements {
		ref := value.(types.Object).Attributes()
		id, _ := ref["id"].(types.String)
		name, _ := ref["name"].(types.String)
		names[id.ValueString()] = name.ValueString()
	}
	selections := migrationGroupSelections(configured, names, groupIDs)
	if len(selections) == 0 {
		return
	}
	var detail strings.Builder
	fmt.Fprintf(&detail, "Replace custom_category with the following group configuration in %s.\n\ngroup = [\n", location)
	for _, id := range slices.Sorted(maps.Keys(selections)) {
		writeMigrationGroup(&detail, selections[id], id, names[id])
	}
	detail.WriteString("]")
	resp.Diagnostics.AddAttributeWarning(attributePath, "custom_category is deprecated", detail.String())
}

type migrationGroupSelection uint8

const (
	migrationGroupByID migrationGroupSelection = 1 << iota
	migrationGroupByName
)

func migrationCategorySelector(value attr.Value) (string, migrationGroupSelection) {
	ref := value.(types.Object).Attributes()
	id, _ := ref["id"].(types.String)
	if id.ValueString() != "" {
		return "id:" + id.ValueString(), migrationGroupByID
	}
	name, _ := ref["name"].(types.String)
	return "name:" + name.ValueString(), migrationGroupByName
}

func migrationGroupSelections(
	configured types.Set, names map[string]string, groupIDs categorygroup.MigrationMappings,
) map[string]migrationGroupSelection {
	selections := make(map[string]migrationGroupSelection, len(names))
	var modes migrationGroupSelection
	refs := configured.Elements()
	for _, value := range refs {
		key, mode := migrationCategorySelector(value)
		modes |= mode
		if len(groupIDs) == 0 {
			continue
		}
		id := groupIDs[key]
		name, ok := names[id]
		if id == "" || !ok || mode == migrationGroupByName && name == "" {
			return nil
		}
		selections[id] |= mode
	}
	if len(groupIDs) != 0 {
		return selections
	}

	// Older state has no category-to-group pairs. A complete set with one reference style can still be rendered.
	if len(names) != len(refs) || modes == migrationGroupByID|migrationGroupByName {
		return nil
	}
	for id, name := range names {
		if id == "" || modes == migrationGroupByName && name == "" {
			return nil
		}
		selections[id] = modes
	}
	return selections
}

func writeMigrationGroup(detail *strings.Builder, selection migrationGroupSelection, id, name string) {
	quoted := func(value string) []byte { return hclwrite.TokensForValue(cty.StringVal(value)).Bytes() }
	if selection == migrationGroupByName {
		fmt.Fprintf(detail, "  { name = %s },\n", quoted(name))
		return
	}
	if selection&migrationGroupByName != 0 {
		fmt.Fprintf(detail, "  # The same group can be referenced as { name = %s }.\n", quoted(name))
	}
	fmt.Fprintf(detail, "  { id = %s },\n", quoted(id))
}
