//go:build acctest

package acc

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// CC2AGRuleSteps exercises category mapping on create and update, direct group
// references, and removal. Each apply is followed by a live refresh and plan.
func CC2AGRuleSteps(
	config func(string) string, target, criteria, categoryID, groupID string,
) []resource.TestStep {
	var steps []resource.TestStep
	addApplyAndRefresh := func(block string, check resource.TestCheckFunc) {
		steps = append(steps,
			resource.TestStep{Config: config(block), Check: check},
			resource.TestStep{RefreshState: true, Check: check},
		)
	}
	categoryBlock := fmt.Sprintf(`{ custom_category = [{ id = %q }] }`, categoryID)
	cleared := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(target, criteria+".group.#", "0"),
		resource.TestCheckResourceAttr(target, criteria+".custom_category.#", "0"),
		resource.TestCheckResourceAttr(target, criteria+".mapped_groups.#", "0"),
	)
	if groupID == "" {
		legacyCategory := resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckTypeSetElemNestedAttrs(target, criteria+".custom_category.*", map[string]string{"id": categoryID}),
			resource.TestCheckResourceAttr(target, criteria+".group.#", "0"),
			resource.TestCheckResourceAttr(target, criteria+".mapped_groups.#", "0"),
		)
		addApplyAndRefresh(categoryBlock, legacyCategory)
		addApplyAndRefresh("{}", cleared)
		addApplyAndRefresh(categoryBlock, legacyCategory)
		addApplyAndRefresh("{}", cleared)
		return WithStableResourceID(steps, target, "rule.id")
	}
	directGroup := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckTypeSetElemNestedAttrs(target, criteria+".group.*", map[string]string{"id": groupID}),
		resource.TestCheckResourceAttr(target, criteria+".custom_category.#", "0"),
		resource.TestCheckResourceAttr(target, criteria+".mapped_groups.#", "0"),
	)
	mappedCategory := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckTypeSetElemNestedAttrs(target, criteria+".custom_category.*", map[string]string{"id": categoryID}),
		resource.TestCheckTypeSetElemNestedAttrs(target, criteria+".mapped_groups.*", map[string]string{"id": groupID}),
		resource.TestCheckResourceAttr(target, criteria+".group.#", "0"),
	)
	if categoryID != "" {
		addApplyAndRefresh(categoryBlock, mappedCategory)
	}
	addApplyAndRefresh(fmt.Sprintf(`{ group = [{ id = %q }] }`, groupID), directGroup)
	if categoryID != "" {
		addApplyAndRefresh(categoryBlock, mappedCategory)
	}
	addApplyAndRefresh("{}", cleared)
	return WithStableResourceID(steps, target, "rule.id")
}
