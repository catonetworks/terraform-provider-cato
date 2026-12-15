//go:build acctest

package group_members

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func TestAccGroupContentMembers(t *testing.T) {
	acc.SkipByEnv(t)
	if os.Getenv("TFACC_ENABLE_ADVANCED_GROUP_CONTENT") != "true" {
		t.Skip("set TFACC_ENABLE_ADVANCED_GROUP_CONTENT=true for an account with Advanced Group content enabled")
	}

	name := acc.GetRandName("group-content")
	config := func(domain, fqdn string) string {
		return acc.ProviderCfg() + fmt.Sprintf(groupContentConfig, name, domain, name+" membership", fqdn)
	}
	check := func(domain, fqdn string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("cato_group.content", "members.#", "2"),
			resource.TestCheckTypeSetElemNestedAttrs("cato_group.content", "members.*", map[string]string{
				"type": "DOMAIN", "name": domain,
			}),
			resource.TestCheckTypeSetElemNestedAttrs("cato_group.content", "members.*", map[string]string{
				"type": "APPLICATION", "id": "zoom",
			}),
			resource.TestCheckResourceAttr("cato_group_members.content", "members.#", "2"),
			resource.TestCheckTypeSetElemNestedAttrs("cato_group_members.content", "members.*", map[string]string{
				"type": "FQDN", "name": fqdn,
			}),
			resource.TestCheckTypeSetElemNestedAttrs("cato_group_members.content", "members.*", map[string]string{
				"type": "SERVICE", "id": "ftp",
			}),
		)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		PreCheck:                 acc.CheckCMAVars(t),
		Steps: []resource.TestStep{
			{Config: config("example.com", "first.example.net"), Check: check("example.com", "first.example.net")},
			{Config: config("example.org", "second.example.net"), Check: check("example.org", "second.example.net")},
		},
	})
}

const groupContentConfig = `
resource "cato_group" "content" {
  name = %q
  members = [
    { type = "DOMAIN", name = %q },
    { type = "APPLICATION", id = "zoom" },
  ]
}

resource "cato_group" "membership_target" {
  name = %q
  members = [{ type = "DOMAIN", name = "example.net" }]
}

resource "cato_group_members" "content" {
  group_name = cato_group.membership_target.name
  members = [
    { type = "FQDN", name = %q },
    { type = "SERVICE", id = "ftp" },
  ]
}
`
