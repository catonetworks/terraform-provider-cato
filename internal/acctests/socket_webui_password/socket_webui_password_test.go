//go:build acctest

package socket_webui_password

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

type socketStatus struct {
	SocketConnectivityStatus cato_models.NetworkConfigSocketWebUISocketConnectivityStatus
	PasswordStatus           cato_models.NetworkConfigSocketWebUIPasswordState
	UpdatedAt                time.Time
}

func TestAccSocketWebUiPasswordRotation(t *testing.T) {
	acc.SkipByEnv(t)
	if os.Getenv("TFACC_ENABLE_SOCKET_WEBUI_PASSWORD_ROTATION") != "true" {
		t.Skip("set TFACC_ENABLE_SOCKET_WEBUI_PASSWORD_ROTATION=true for a dedicated Socket")
	}
	acc.RequireLive(t)
	socketID := requireSocketFixture(t)

	client, err := cato.New(acc.CatoEndpoint, acc.CatoToken, acc.CatoAccountID, &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, map[string]string{"User-Agent": "cato-terraform-test"})
	if err != nil {
		t.Fatal("could not configure the Socket password status client")
	}
	before, err := readSocketStatus(t.Context(), client, socketID)
	if err != nil {
		t.Fatal(err)
	}
	if before.SocketConnectivityStatus != cato_models.NetworkConfigSocketWebUISocketConnectivityStatusConnected ||
		before.PasswordStatus == cato_models.NetworkConfigSocketWebUIPasswordStateUnknown ||
		before.PasswordStatus == cato_models.NetworkConfigSocketWebUIPasswordStateUnsupported {
		t.Fatal("the test requires a connected Socket with a known, supported password state")
	}

	// An after-create trigger invokes the Action once. Destroy only removes the
	// local terraform_data fixture. The Socket keeps the replacement password.
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acc.TestAccProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "cato" {
  version_check_disabled = true
}

action "cato_socket_webui_update_password" "test" {
  config {
    socket_ref = {
      by    = "ID"
      input = %q
    }
  }
}

resource "terraform_data" "test_rotation" {
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.cato_socket_webui_update_password.test]
    }
  }
}
`, socketID),
			Check: func(_ *terraform.State) error {
				after, err := readSocketStatus(t.Context(), client, socketID)
				if err != nil {
					return err
				}
				if after.PasswordStatus != cato_models.NetworkConfigSocketWebUIPasswordStateConfigured || !after.UpdatedAt.After(before.UpdatedAt) {
					return fmt.Errorf("the Socket status did not confirm a new password update")
				}
				return nil
			},
		}},
	})
}

func requireSocketFixture(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC_MOCK") != "" {
		t.Fatal("unset TF_ACC_MOCK for this live test")
	}
	if os.Getenv("TFACC_SOCKET_WEBUI_TEST_ACCOUNT_ID") != acc.CatoAccountID {
		t.Fatal("set TFACC_SOCKET_WEBUI_TEST_ACCOUNT_ID to the dedicated test account")
	}
	endpoint, err := url.Parse(acc.CatoEndpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil {
		t.Fatal("the test requires an HTTPS Cato API endpoint")
	}
	socketID := os.Getenv("TFACC_SOCKET_WEBUI_TEST_SOCKET_ID")
	id, err := strconv.ParseUint(socketID, 10, 64)
	if err != nil || id == 0 {
		t.Fatal("set TFACC_SOCKET_WEBUI_TEST_SOCKET_ID to the dedicated Socket's numeric ID")
	}
	current := os.Getenv("CATO_SOCKET_WEBUI_CURRENT_PASSWORD")
	replacement := os.Getenv("CATO_SOCKET_WEBUI_NEW_PASSWORD")
	if current == "" || replacement == "" || current == replacement {
		t.Fatal("set distinct current and new Socket WebUI passwords in the process environment")
	}
	return socketID
}

func readSocketStatus(ctx context.Context, client *cato.Client, socketID string) (*socketStatus, error) {
	response, err := client.SocketWebUIPasswordStatus(ctx, acc.CatoAccountID, cato_models.NetworkConfigSocketWebUIPasswordStatusInput{
		Socket: &cato_models.SocketRefInput{By: cato_models.ObjectRefByID, Input: socketID},
	})
	if err != nil {
		return nil, fmt.Errorf("could not read Socket password status from the Cato API")
	}
	status := response.GetNetworkConfig().GetSocketWebUI().GetPasswordStatus()
	passwordStatus := status.GetPasswordStatus()
	if status.GetSocket().GetID() != socketID || passwordStatus == nil || *passwordStatus == "" {
		return nil, fmt.Errorf("the Cato API did not return password status for the selected Socket")
	}
	result := &socketStatus{PasswordStatus: *passwordStatus}
	if connectivity := status.GetSocketConnectivityStatus(); connectivity != nil {
		result.SocketConnectivityStatus = *connectivity
	}
	if lastUpdated := status.GetLastUpdated(); lastUpdated != nil && *lastUpdated != "" {
		result.UpdatedAt, err = time.Parse(time.RFC3339, *lastUpdated)
		if err != nil {
			return nil, fmt.Errorf("the Cato API returned an invalid Socket password update timestamp")
		}
	}
	return result, nil
}
