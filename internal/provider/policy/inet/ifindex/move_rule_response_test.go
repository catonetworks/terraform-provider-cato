package ifindex

import (
	"encoding/json"
	"testing"

	cato_go_sdk "github.com/catonetworks/cato-go-sdk"
	"github.com/stretchr/testify/require"
)

func TestMoveRuleResponseRequiresPayload(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`null`, `{}`, `{"policy":{"internetFirewall":{}}}`} {
		t.Run(raw, func(t *testing.T) {
			var response *cato_go_sdk.PolicyInternetFirewallMoveRule
			require.NoError(t, json.Unmarshal([]byte(raw), &response))
			require.Error(t, internetFirewallMoveRuleError(response, nil))
		})
	}
}
