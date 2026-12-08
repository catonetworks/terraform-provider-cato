//go:build acctest

package if_rules_index

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func TestAccIfRulesIndex_ReorderWithChildPolicy(t *testing.T) {
	acc.SkipByEnv(t)
	acc.RequireLive(t)
	cfg := newIfRulesIndexCfg(t)
	config := func(step int) string {
		main := strings.Replace(cfg.getTwoRuleReorderTF(step, false), `resource "cato_bulk_if_move_rule" "this" {`,
			`resource "cato_bulk_if_move_rule" "this" {
 depends_on = [cato_if_rule.child, cato_if_section.child_empty]`, 1)
		return main + fmt.Sprintf(`
resource "cato_if_sub_policy" "child" {
 name = "%[1]s-child"
 description = "bulk reorder child isolation"
 at = {position = "LAST_IN_POLICY"}
 scope = {enabled = false, source = {}, destination = {domain = ["child-scope.invalid"]}}
}
resource "cato_if_section" "child_used" {
 sub_policy_id = cato_if_sub_policy.child.id
 at = {position = "LAST_IN_POLICY"}
 section = {name = "%[1]s-child-used"}
}
resource "cato_if_section" "child_empty" {
 sub_policy_id = cato_if_sub_policy.child.id
 at = {position = "LAST_IN_POLICY"}
 section = {name = "%[1]s-child-empty"}
}
resource "cato_if_rule" "child" {
 sub_policy_id = cato_if_sub_policy.child.id
 at = {position = "FIRST_IN_SECTION", ref = cato_if_section.child_used.section.id}
 rule = {
  name = "%[1]s-child-rule"
  enabled = false
  action = "BLOCK"
  tracking = {event = {enabled = false}}
  source = {}
  destination = {domain = ["child-rule.invalid"]}
 }
}
`, cfg.name)
	}
	childUnchanged := func(state *terraform.State) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		childID := state.RootModule().Resources["cato_if_sub_policy.child"].Primary.ID
		emptyID := state.RootModule().Resources["cato_if_section.child_empty"].Primary.Attributes["section.id"]
		ruleID := state.RootModule().Resources["cato_if_rule.child"].Primary.Attributes["rule.id"]
		sections, err := acc.GetClient(t).PolicyInternetFirewallSectionsIndex(ctx, acc.CatoAccountID)
		if err != nil {
			return err
		}
		emptyFound := false
		for _, row := range sections.Policy.InternetFirewall.Policy.Sections {
			if row.Section.ID == emptyID {
				if row.Section.SubPolicyID == nil || *row.Section.SubPolicyID != childID {
					return fmt.Errorf("empty section lost child-policy ownership")
				}
				emptyFound = true
			}
		}
		if !emptyFound {
			return fmt.Errorf("empty child section disappeared during main-policy reorder")
		}
		rules, err := acc.GetClient(t).PolicyInternetFirewallRulesIndex(ctx, acc.CatoAccountID)
		if err != nil {
			return err
		}
		ruleFound := false
		for _, row := range rules.Policy.InternetFirewall.Policy.Rules {
			if row.Rule.Section.ID == emptyID {
				return fmt.Errorf("main-policy reorder populated the empty child section")
			}
			if row.Rule.ID == ruleID {
				if row.Rule.Section.SubPolicyID == nil || *row.Rule.Section.SubPolicyID != childID {
					return fmt.Errorf("child rule lost its policy ownership")
				}
				ruleFound = true
			}
		}
		if ruleFound {
			return nil
		}
		return fmt.Errorf("child rule disappeared during main-policy reorder")
	}
	steps := []resource.TestStep{
		{Config: config(0), Check: resource.ComposeAggregateTestCheckFunc(acc.AssertIfwRuleNamesOrderInSection(t, cfg.name+"-sec", cfg.name+"-a", cfg.name+"-b"), childUnchanged)},
		{Config: config(1), Check: resource.ComposeAggregateTestCheckFunc(acc.AssertIfwRuleNamesOrderInSection(t, cfg.name+"-sec", cfg.name+"-b", cfg.name+"-a"), childUnchanged)},
		{Config: config(1), PlanOnly: true, ExpectNonEmptyPlan: false},
	}
	steps = acc.WithStableResourceID(steps, "cato_if_sub_policy.child", "id")
	steps = acc.WithStableResourceID(steps, "cato_if_rule.child", "rule.id")
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories, Steps: steps})
}
