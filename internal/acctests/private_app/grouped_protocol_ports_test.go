//go:build acctest

package private_app

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func TestAccPrivateApp_GroupedProtocolPorts(t *testing.T) {
	acc.SkipByEnv(t)
	acc.RequireLive(t)
	name := acc.GetRandName("private_app_grouped")
	address := acc.GetRandIP()
	const target = "cato_private_app.grouped"
	config := func(ports string) string {
		return acc.ProviderCfg() + fmt.Sprintf(`
resource "cato_private_app" "grouped" {
 name = %q
 internal_app_address = %q
 allow_icmp_protocol = false
 probing_enabled = false
 published = false
 protocol_ports = [{ protocol = "TCP", ports = [%s] }]
}`, name, address, ports)
	}
	grouped := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(target, "protocol_ports.#", "1"),
		resource.TestCheckTypeSetElemNestedAttrs(target, "protocol_ports.*", map[string]string{"protocol": "TCP", "ports.#": "2"}),
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		Steps: acc.WithStableResourceID([]resource.TestStep{
			{Config: config("443, 8443"), Check: grouped},
			{Config: config("443, 8443"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{Config: config("443, 9443"), Check: grouped},
			{Config: config("443, 9443"), PlanOnly: true, ExpectNonEmptyPlan: false},
		}, target, "id"),
	})
}
