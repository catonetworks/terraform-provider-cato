//go:build acctest

package if_rules_index

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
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
 depends_on = [cato_if_rule.child]`, 1)
		return main + fmt.Sprintf(`
resource "cato_if_sub_policy" "child" {
 name = "%[1]s-child"
 description = "bulk reorder child isolation"
 # Anchor the scope after an owned rule so section creation cannot race placement.
 at = {position = "AFTER_RULE", ref = cato_if_rule.b.rule.id}
 scope = {enabled = false, source = {}, destination = {domain = ["child-scope.invalid"]}}
}
resource "cato_if_rule" "child" {
 sub_policy_id = cato_if_sub_policy.child.id
 at = {position = "LAST_IN_POLICY"}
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
		ruleID := state.RootModule().Resources["cato_if_rule.child"].Primary.Attributes["rule.id"]
		policy, err := acc.GetClient(t).Policy(ctx, &cato_models.InternetFirewallPolicyInput{Revision: &cato_models.PolicyRevisionInput{Type: new(cato_models.PolicyRevisionTypePublic)}}, nil, acc.CatoAccountID)
		if err != nil {
			return err
		}
		for _, row := range policy.GetPolicy().GetInternetFirewall().GetPolicy().GetRules() {
			if row.GetRule().GetID() == ruleID {
				if row.GetSubPolicy() == nil || row.GetSubPolicy().GetID() != childID {
					return fmt.Errorf("child rule lost its policy ownership")
				}
				return nil
			}
		}
		return fmt.Errorf("child rule disappeared during main-policy reorder")
	}
	steps := []resource.TestStep{
		{Config: config(0), Check: resource.ComposeAggregateTestCheckFunc(acc.AssertIfwRuleNamesOrderInSection(t, cfg.name+"-sec", cfg.name+"-a", cfg.name+"-b", cfg.name+"-child"), childUnchanged)},
		{Config: config(1), Check: resource.ComposeAggregateTestCheckFunc(acc.AssertIfwRuleNamesOrderInSection(t, cfg.name+"-sec", cfg.name+"-b", cfg.name+"-a", cfg.name+"-child"), childUnchanged)},
		{Config: config(1), PlanOnly: true, ExpectNonEmptyPlan: false},
	}
	steps = acc.WithStableResourceID(steps, "cato_if_sub_policy.child", "id")
	steps = acc.WithStableResourceID(steps, "cato_if_rule.child", "rule.id")
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories, Steps: steps})
}
