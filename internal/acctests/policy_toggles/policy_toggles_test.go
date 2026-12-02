//go:build acctest

package policy_toggles

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

func TestAccPolicyTogglesPreserveDraft(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run live policy tests")
	}
	acc.CheckCMAVars(t)()
	t.Setenv("DISABLE_POLICY_RULE_CLEANUP", "true")
	for _, tc := range []struct {
		resourceName string
		field        string
	}{
		{"internet_firewall_policy", "internetFirewall"},
		{"wan_firewall_policy", "wanFirewall"},
		{"tls_policy", "tlsInspect"},
		{"socket_lan_policy", "socketLan"},
	} {
		t.Run(tc.resourceName, func(t *testing.T) {
			testPolicyToggle(t, tc.resourceName, tc.field)
		})
	}
}

func testPolicyToggle(t *testing.T, name, field string) {
	t.Helper()
	policy := policyAPI{client: acc.GetClient(t), field: field}
	original, err := policy.read("PUBLIC")
	require.NoError(t, err)
	draft, err := policy.read("PRIVATE")
	require.NoError(t, err)
	require.Empty(t, draft.RevisionID(), "the test needs an empty default draft slot")

	t.Cleanup(func() {
		if err := policy.restoreToggle(original.Enabled); err != nil {
			t.Errorf("restore original enabled=%t: %v", original.Enabled, err)
		}
	})

	marker := acc.GetRandName("policy_toggle_draft")
	t.Cleanup(func() {
		if err := policy.cleanupMarker(marker); err != nil {
			t.Errorf("clean up policy draft fixture: %v", err)
		}
	})

	// Omitting the revision creates the default draft for this API identity.
	// An explicitly named draft would not exercise the unqualified publish path.
	added, err := policy.mutate("", "$name: String!", `addSection(input: {
		at: {position: LAST_IN_POLICY}, section: {name: $name}
	})`, "section { section { id } }", map[string]any{"name": marker})
	require.NoError(t, err)
	require.NotNil(t, added.Section)
	require.NotEmpty(t, added.Section.Section.ID)

	draft, err = policy.read("PRIVATE")
	require.NoError(t, err)
	require.NotEmpty(t, draft.RevisionID())
	require.Equal(t, added.Section.Section.ID, draft.SectionID(marker))
	require.NoError(t, policy.checkPublished(original.Enabled, marker))

	address := "cato_" + name + ".test"
	step := func(enabled bool) resource.TestStep {
		return resource.TestStep{
			Config: acc.ProviderCfg() + fmt.Sprintf("\nresource %q \"test\" { enabled = %t }\n", "cato_"+name, enabled),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "enabled", strconv.FormatBool(enabled)),
				func(_ *terraform.State) error {
					if err := policy.checkPublished(enabled, marker); err != nil {
						return err
					}
					current, err := policy.read("PRIVATE")
					if err != nil {
						return err
					}
					if current.RevisionID() != draft.RevisionID() || current.SectionID(marker) != draft.SectionID(marker) {
						return fmt.Errorf("the original draft and its section must remain after applying enabled=%t", enabled)
					}
					return nil
				},
			),
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		PreCheck:                 acc.CheckCMAVars(t),
		Steps:                    []resource.TestStep{step(!original.Enabled), step(original.Enabled)},
	})
}
