//go:build acctest

package socket_site

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func TestAccSocketSite_InvalidNativeInterface(t *testing.T) {
	acc.SkipByEnv(t)
	acc.RequireLive(t)
	cfg := newsocketSiteCfg(t)
	valid := cfg.getTfConfigBasic(0)
	invalid := strings.Replace(valid, "native_range = {", "native_range = {\n interface_index = \"INT_5\"", 1)
	if invalid == valid {
		t.Fatal("native-range fixture was not modified")
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: invalid, PlanOnly: true, ExpectError: regexp.MustCompile(`interface_index.*INT_5.*SOCKET_X1500`)},
			// Reuse the name: a rejected configuration must not leave an orphaned site.
			{Config: valid, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("cato_socket_site.this", "id"),
				resource.TestCheckResourceAttr("cato_socket_site.this", "native_range.interface_index", "LAN1"),
			)},
		},
	})
}
