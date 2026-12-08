//go:build acctest

package if_rule

import (
	"context"
	"testing"
	"time"

	cato_models "github.com/catonetworks/cato-go-sdk/models"
	"github.com/catonetworks/cato-go-sdk/scalars"

	"github.com/catonetworks/terraform-provider-cato/internal/acctests/acc"
)

// Own directory users so this reference test does not depend on shared vpnUser
// lookup fixtures that can be stale or invalid for firewall source criteria.
func createFirewallTestUser(t *testing.T) acc.Ref {
	t.Helper()
	client := acc.GetClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	name := acc.GetRandName("if_user")
	response, err := client.UserCreateUser(ctx, acc.CatoAccountID, cato_models.CreateUserInput{FirstName: "Terraform", LastName: name, Email: name + "@example.invalid"})
	if err != nil {
		t.Fatalf("create firewall fixture user: %v", err)
	}
	user := response.GetUser().GetCreateUser().GetUser()
	if user == nil || user.ID == "" {
		t.Fatal("firewall fixture user creation returned no identity")
	}
	id := user.ID
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		result, err := client.UserDeleteUser(ctx, acc.CatoAccountID, cato_models.DeleteUserInput{UserID: []scalars.Long{scalars.Long(id)}})
		if err != nil {
			t.Errorf("delete firewall fixture user %s: %v", id, err)
			return
		}
		status := result.GetUser().GetDeleteUser().GetStatus()
		if status == nil || *status != cato_models.DeleteUserStatusSuccess {
			t.Errorf("API did not confirm deletion of firewall fixture user %s", id)
		}
	})
	if user.DisplayName == "" {
		t.Fatal("firewall fixture user returned no display name")
	}
	return acc.Ref{ID: id, Name: user.DisplayName}
}
