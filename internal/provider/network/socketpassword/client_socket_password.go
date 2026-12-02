package socketpassword

import (
	"context"
	"errors"
	"net/http"

	cato "github.com/catonetworks/cato-go-sdk"
	cato_models "github.com/catonetworks/cato-go-sdk/models"
)

const uncertainOutcome = "the Cato API did not confirm the password update. Check the Socket before attempting another rotation"

var errUnconfirmed = errors.New(uncertainOutcome)

func (a *updatePasswordAction) updatePassword(
	ctx context.Context, socket *cato_models.SocketRefInput, currentPassword, newPassword string,
) error {
	accountID := a.service.AccountID()
	client, err := cato.New(a.service.BaseURL, a.service.Token, accountID, a.httpClient, map[string]string{"User-Agent": a.userAgent})
	if err != nil {
		return errors.New("could not configure the Cato SDK for the Socket password update")
	}

	_, err = client.SocketWebUIUpdatePassword(ctx, accountID, cato_models.NetworkConfigSocketWebUIUpdatePasswordInput{
		Socket:          socket,
		CurrentPassword: currentPassword,
		NewPassword:     newPassword,
	})
	if err != nil {
		if errors.Is(err, cato.ErrSocketPasswordUpdateEndpoint) || errors.Is(err, cato.ErrSocketPasswordStatusPersistenceFailed) {
			return err
		}
		var rejected *cato.SocketPasswordUpdateError
		if errors.As(err, &rejected) {
			if rejected.StatusCode == http.StatusUnauthorized || rejected.StatusCode == http.StatusForbidden {
				return errors.New("the Cato API denied access. Check the API credentials and Socket WebUI permissions")
			}
			return updatePasswordError(rejected.Code)
		}
		return errUnconfirmed
	}
	return nil
}

func updatePasswordError(code string) error {
	switch code {
	case "WRONG_CURRENT_PASSWORD":
		return errors.New("the current Socket WebUI password is incorrect")
	case "PASSWORD_POLICY_REJECTED":
		return errors.New("the new password does not meet the Socket password policy")
	case "INVALID_INPUT":
		return errors.New("the Cato API rejected the Socket password update input")
	case "INVALID_SOCKET_REFERENCE":
		return errors.New("the Cato API rejected the Socket reference. Use an unambiguous Socket ID or exact name")
	case "SOCKET_NOT_FOUND", "SOCKET_NOT_REGISTERED":
		return errors.New("the Socket reference must identify a registered Socket in the configured account")
	case "PASSWORD_MANAGEMENT_DISABLED":
		return errors.New("centralized password management is unavailable for this Socket")
	default:
		return errUnconfirmed
	}
}
