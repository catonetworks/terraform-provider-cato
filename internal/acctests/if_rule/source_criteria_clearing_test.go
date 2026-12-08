//go:build acctest

package if_rule

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func TestAccInternetFw_SourceCriteriaClearing(t *testing.T) {
	acc.SkipByEnv(t)
	acc.RequireLive(t)
	name := acc.GetRandName("source_clear")
	const target = "cato_if_rule.source_clear"
	config := func(source, description string) string {
		return acc.ProviderCfg() + fmt.Sprintf(`
resource "cato_if_rule" "source_clear" {
 at = { position = "LAST_IN_POLICY" }
 rule = {
  name = %q
  description = %q
  enabled = false
  action = "BLOCK"
  tracking = {event = {enabled = false}}
  destination = {domain = ["source-clear.invalid"]}
  source = {%s}
 }
}`, name, description, source)
	}
	check := func(ips, subnets []string) resource.TestCheckFunc {
		return func(state *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			published := &models.PolicyRevisionInput{Type: new(models.PolicyRevisionTypePublic)}
			response, err := acc.GetClient(t).Policy(ctx, &models.InternetFirewallPolicyInput{Revision: published}, nil, acc.CatoAccountID)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(response)
			if err != nil {
				return err
			}
			var snapshot struct {
				Policy map[string]struct {
					Policy struct {
						Rules []struct {
							Rule struct {
								ID     string
								Source struct {
									IP     []string
									Subnet []string
								}
							}
						}
					}
				}
			}
			if err := json.Unmarshal(raw, &snapshot); err != nil {
				return err
			}
			id := state.RootModule().Resources[target].Primary.Attributes["rule.id"]
			for _, row := range snapshot.Policy["internetFirewall"].Policy.Rules {
				if row.Rule.ID != id {
					continue
				}
				if !slices.Equal(row.Rule.Source.IP, ips) || !slices.Equal(row.Rule.Source.Subnet, subnets) {
					return fmt.Errorf("published rule source: got IP=%v subnet=%v; want IP=%v subnet=%v", row.Rule.Source.IP, row.Rule.Source.Subnet, ips, subnets)
				}
				return nil
			}
			return fmt.Errorf("source-clear rule %s is absent from the published policy", id)
		}
	}
	both := `ip=["198.18.0.81"], subnet=["198.18.1.0/24"]`
	subnet := `subnet=["198.18.1.0/24"]`
	ip := `ip=["198.18.0.81"]`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		Steps: acc.WithStableResourceID([]resource.TestStep{
			{Config: config(both, "initial"), Check: check([]string{"198.18.0.81"}, []string{"198.18.1.0/24"})},
			{Config: config(both, "description only"), Check: check([]string{"198.18.0.81"}, []string{"198.18.1.0/24"})},
			{Config: config(subnet, "remove IP"), Check: check(nil, []string{"198.18.1.0/24"})},
			{Config: config(ip, "remove subnet"), Check: check([]string{"198.18.0.81"}, nil)},
			{Config: config("", "clear all"), Check: check(nil, nil)},
			{Config: config("", "clear all"), PlanOnly: true, ExpectNonEmptyPlan: false},
		}, target, "rule.id"),
	})
}
