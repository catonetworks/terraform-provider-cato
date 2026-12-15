package categorygroup

import (
	"slices"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type AppliedGroups struct {
	Rule        []string
	Exceptions  map[string][]string
	Unsupported bool
}

type ReferenceClear struct {
	Group          bool
	CustomCategory bool
}

func (c ReferenceClear) Any() bool {
	return c.Group || c.CustomCategory
}

func (c ReferenceClear) Apply(categories *[]*cato_models.CustomCategoryRefInput, groups *[]*cato_models.GroupRefInput) {
	if c.Group {
		*groups = []*cato_models.GroupRefInput{}
	}
	if c.CustomCategory {
		*categories = []*cato_models.CustomCategoryRefInput{}
	}
}

type GroupClears struct {
	Rule ReferenceClear
	// Exceptions uses the plan element order that the input converters preserve.
	Exceptions  map[int]ReferenceClear
	Unsupported bool
}

func (c GroupClears) ApplyRule(categories *[]*cato_models.CustomCategoryRefInput, groups *[]*cato_models.GroupRefInput) {
	c.Rule.Apply(categories, groups)
	if (c.Unsupported || c.Rule.CustomCategory) && IsGroupClear(*groups) {
		*groups = nil
	}
}

type criteriaClear struct {
	checkGroup      bool
	directGroup     bool
	categoryChanged bool
	legacyRemoval   bool
	mappedGroups    types.Set
}

func (c criteriaClear) needsRead(mapping Mapping) bool {
	return mapping != nil && c.categoryChanged || c.checkGroup && !c.directGroup && len(c.mappedGroups.Elements()) > 0
}

func (c criteriaClear) resolve(applied []string, checked, unsupported bool) ReferenceClear {
	if unsupported || checked && len(applied) == 0 && c.legacyRemoval {
		return ReferenceClear{CustomCategory: c.legacyRemoval}
	}
	return ReferenceClear{Group: c.checkGroup && (c.directGroup || hasAppliedGroup(c.mappedGroups, applied))}
}

type exceptionClear struct {
	priorName string
	criteria  criteriaClear
}

// GroupsToClear checks the current rule for applied groups before clearing criteria.
func (m Mapping) GroupsToClear(plan, prior types.Object, field string, read func(ruleID string) AppliedGroups) GroupClears {
	ruleID, _ := prior.Attributes()["id"].(types.String)
	if ruleID.ValueString() == "" {
		return GroupClears{}
	}
	root := m.criteriaToClear(plan, prior, field)
	exceptions := m.exceptionCriteriaToClear(plan, prior, field)
	var applied AppliedGroups
	needsRead := root.needsRead(m)
	for _, exception := range exceptions {
		needsRead = needsRead || exception.criteria.needsRead(m)
	}
	if needsRead {
		applied = read(ruleID.ValueString())
	}
	clears := GroupClears{
		Rule: root.resolve(applied.Rule, needsRead, applied.Unsupported), Unsupported: applied.Unsupported,
		Exceptions: make(map[int]ReferenceClear),
	}
	for index, exception := range exceptions {
		fields := exception.criteria.resolve(applied.Exceptions[exception.priorName], needsRead, applied.Unsupported)
		if fields.Any() {
			clears.Exceptions[index] = fields
		}
	}
	return clears
}

func (m Mapping) criteriaToClear(plan, prior types.Object, field string) criteriaClear {
	criteria, _ := plan.Attributes()[field].(types.Object)
	groups, _ := criteria.Attributes()["group"].(types.Set)
	categories, _ := criteria.Attributes()["custom_category"].(types.Set)
	if criteria.IsUnknown() || groups.IsUnknown() || categories.IsUnknown() || len(groups.Elements()) > 0 {
		return criteriaClear{}
	}
	previous, _ := prior.Attributes()[field].(types.Object)
	mapped, _ := previous.Attributes()["mapped_groups"].(types.Set)
	priorCategories, _ := previous.Attributes()["custom_category"].(types.Set)
	hadCategories := len(priorCategories.Elements()) > 0
	return criteriaClear{
		checkGroup:      m == nil || len(categories.Elements()) == 0,
		directGroup:     HasReferences(previous, "group"),
		categoryChanged: hadCategories && !SameConfiguredCategories(categories, priorCategories),
		legacyRemoval:   hadCategories && len(categories.Elements()) == 0,
		mappedGroups:    mapped,
	}
}

func (m Mapping) exceptionCriteriaToClear(plan, prior types.Object, field string) map[int]exceptionClear {
	planned, _ := plan.Attributes()["exceptions"].(types.Set)
	previous, _ := prior.Attributes()["exceptions"].(types.Set)
	bySelectors := func(next, old types.Object) bool { return sameExceptionSelectors(next, old, field) }
	byCategories := func(next, old types.Object) bool {
		categories := exceptionCategories(next, field)
		return len(categories.Elements()) > 0 && SameConfiguredCategories(categories, exceptionCategories(old, field))
	}
	matched := matchExceptions(planned, previous,
		func(next, old types.Object) bool { return bySelectors(next, old) && byCategories(next, old) },
		bySelectors, byCategories, func(_, _ types.Object) bool { return true })
	plannedElements, previousElements := planned.Elements(), previous.Elements()
	previousNames := exceptionNameIndices(previousElements)
	clears := make(map[int]exceptionClear, len(matched))
	for index, priorIndex := range matched {
		next, candidate := plannedElements[index].(types.Object), previousElements[priorIndex].(types.Object)
		name := exceptionName(candidate)
		if previousNames[name] == priorIndex {
			clears[index] = exceptionClear{priorName: name, criteria: m.criteriaToClear(next, candidate, field)}
		}
	}
	return clears
}

func hasAppliedGroup(mapped types.Set, applied []string) bool {
	for _, value := range mapped.Elements() {
		id := refID(value)
		if id != "" && slices.Contains(applied, id) {
			return true
		}
	}
	return false
}

func GroupRefIDs(groups []*cato_models.GroupRef) []string {
	ids := make([]string, 0, len(groups))
	for _, group := range groups {
		if group != nil {
			ids = append(ids, group.ID)
		}
	}
	return ids
}

func GroupIDs[T interface{ GetID() string }](groups []T) []string {
	ids := make([]string, 0, len(groups))
	for _, group := range groups {
		ids = append(ids, group.GetID())
	}
	return ids
}
