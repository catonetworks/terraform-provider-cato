package categorygroup

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func exceptionName(exception types.Object) string {
	name, _ := exception.Attributes()["name"].(types.String)
	return name.ValueString()
}

func exceptionCategories(exception types.Object, field string) types.Set {
	criteria, _ := exception.Attributes()[field].(types.Object)
	categories, _ := criteria.Attributes()["custom_category"].(types.Set)
	return categories
}

// Duplicate names cannot identify an exception for a name-based lookup.
func exceptionNameIndices(elements []attr.Value) map[string]int {
	names := make(map[string]int)
	for index, element := range elements {
		exception := element.(types.Object)
		if exception.IsUnknown() || exception.IsNull() {
			continue
		}
		name := exceptionName(exception)
		if _, duplicate := names[name]; duplicate {
			names[name] = -1
		} else {
			names[name] = index
		}
	}
	return names
}

type exceptionMatcher func(next, old types.Object) bool

// matchExceptions reserves explicit names, then pairs unnamed exceptions using
// progressively weaker matches. Each match must have a unique candidate and
// cannot take a candidate already claimed by another exception.
func matchExceptions(planned, previous types.Set, matchers ...exceptionMatcher) map[int]int {
	next, prior := planned.Elements(), previous.Elements()
	matches := make(map[int]int)
	nextNames, priorNames := exceptionNameIndices(next), exceptionNameIndices(prior)
	claimed := make(map[int]bool)
	for priorIndex, element := range prior {
		name := exceptionName(element.(types.Object))
		if nextIndex, found := nextNames[name]; name != "" && found {
			claimed[priorIndex] = true
			if nextIndex >= 0 && priorNames[name] == priorIndex {
				matches[nextIndex] = priorIndex
			}
		}
	}
	for _, matcher := range matchers {
		for matchUnnamedExceptions(next, prior, matches, claimed, matcher) {
			// A unique match can disambiguate another exception in this pass.
		}
	}
	return matches
}

func matchUnnamedExceptions(next, prior []attr.Value, matches map[int]int, claimed map[int]bool, matcher exceptionMatcher) bool {
	proposed := make(map[int]int)
	counts := make(map[int]int)
	for nextIndex, element := range next {
		exception := element.(types.Object)
		if _, matched := matches[nextIndex]; matched || exception.IsUnknown() || exception.IsNull() || exceptionName(exception) != "" {
			continue
		}
		if priorIndex := uniqueExceptionMatch(exception, prior, claimed, matcher); priorIndex >= 0 {
			proposed[nextIndex] = priorIndex
			counts[priorIndex]++
		}
	}
	progress := false
	for nextIndex, priorIndex := range proposed {
		if counts[priorIndex] == 1 {
			matches[nextIndex], claimed[priorIndex], progress = priorIndex, true, true
		}
	}
	return progress
}

func uniqueExceptionMatch(next types.Object, prior []attr.Value, claimed map[int]bool, matcher exceptionMatcher) int {
	match := -1
	for index, element := range prior {
		old := element.(types.Object)
		if claimed[index] || old.IsUnknown() || old.IsNull() || !matcher(next, old) {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = index
	}
	return match
}

// RestoreExceptionCategories preserves the requested category references after
// correlating API exceptions, including exceptions that were unnamed in the plan.
func (m Mapping) RestoreExceptionCategories(ctx context.Context, rule types.Object, applied types.Set, diags *diag.Diagnostics) types.Set {
	planned, _ := rule.Attributes()["exceptions"].(types.Set)
	if len(m) == 0 || !RuleHasReferences(rule, "custom_category") || len(planned.Elements()) == 0 {
		return applied
	}
	const field = "application"
	bySelectors := func(next, old types.Object) bool { return sameExceptionSelectors(next, old, field) }
	matched := matchExceptions(planned, applied,
		func(next, old types.Object) bool {
			return bySelectors(next, old) && m.matchesAppliedCategories(exceptionCategories(next, field), Application(old))
		}, bySelectors)
	want, current := planned.Elements(), applied.Elements()
	for desiredIndex, appliedIndex := range matched {
		categories := exceptionCategories(want[desiredIndex].(types.Object), field)
		if len(categories.Elements()) == 0 {
			continue
		}
		exception := current[appliedIndex].(types.Object)
		application := Application(exception)
		attrs := application.Attributes()
		groupSet, supported := attrs["group"].(types.Set)
		if !supported {
			continue
		}
		app, appDiags := m.ApplicationState(ctx, application.AttributeTypes(ctx), Application(want[desiredIndex].(types.Object)), groupSet, attrs)
		diags.Append(appDiags...)
		exceptionAttrs := exception.Attributes()
		exceptionAttrs[field] = app
		value, valueDiags := types.ObjectValue(exception.AttributeTypes(ctx), exceptionAttrs)
		diags.Append(valueDiags...)
		current[appliedIndex] = value
	}
	result, setDiags := types.SetValue(applied.ElementType(ctx), current)
	diags.Append(setDiags...)
	return result
}

func (m Mapping) matchesAppliedCategories(wanted types.Set, application types.Object) bool {
	if len(wanted.Elements()) == 0 {
		return false
	}
	actual, _ := application.Attributes()["custom_category"].(types.Set)
	if SameConfiguredCategories(wanted, actual) {
		return true
	}
	groups, _ := application.Attributes()["group"].(types.Set)
	groupRefs := groups.Elements()
	for _, value := range wanted.Elements() {
		ref := categoryReference(value)
		if ref == nil {
			return false
		}
		match := m.findGroup(ref)
		if match == nil || !slices.ContainsFunc(groupRefs, func(group attr.Value) bool { return refID(group) == match.GetGroupID() }) {
			return false
		}
	}
	return true
}

func sameExceptionSelectors(next, prior types.Object, field string) bool {
	previous := prior.Attributes()
	for name, value := range next.Attributes() {
		switch name {
		case "name":
			continue
		case field:
			criteria, _ := value.(types.Object)
			oldCriteria, _ := previous[name].(types.Object)
			previousSelectors := oldCriteria.Attributes()
			for key, selector := range criteria.Attributes() {
				if key == "custom_category" || key == "group" || key == "mapped_groups" {
					continue
				}
				if !matchesConfiguredSelector(selector, previousSelectors[key]) {
					return false
				}
			}
		default:
			if !matchesConfiguredSelector(value, previous[name]) {
				return false
			}
		}
	}
	return true
}

// Match known criteria against their hydrated state. An omitted or unresolved
// selector contributes no evidence for identifying an unnamed exception.
func matchesConfiguredSelector(next, prior attr.Value) bool {
	if next.IsNull() || next.IsUnknown() || next.Equal(prior) {
		return true
	}
	switch selector := next.(type) {
	case types.Object:
		old, _ := prior.(types.Object)
		previous := old.Attributes()
		for name, value := range selector.Attributes() {
			if !matchesConfiguredSelector(value, previous[name]) {
				return false
			}
		}
		return true
	case types.List:
		elements := selector.Elements()
		old, _ := prior.(types.List)
		return len(elements) == 0 || slices.EqualFunc(elements, old.Elements(), matchesConfiguredSelector)
	case types.Set:
		return matchesConfiguredSet(selector, prior)
	default:
		return false
	}
}

func matchesConfiguredSet(next types.Set, prior attr.Value) bool {
	elements := next.Elements()
	if len(elements) == 0 {
		return true
	}
	reference, ok := elements[0].(types.Object)
	if !ok {
		return false
	}
	attrs := reference.Attributes()
	_, hasID := attrs["id"].(types.String)
	_, hasName := attrs["name"].(types.String)
	old, ok := prior.(types.Set)
	return ok && len(attrs) == 2 && hasID && hasName && SameConfiguredCategories(next, old)
}
