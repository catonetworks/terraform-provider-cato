package socketpassword

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const updatePasswordMutation = `mutation SocketWebUiUpdatePassword($accountId: ID!, $input: NetworkConfigSocketWebUiUpdatePasswordInput!) {
  networkConfig(accountId: $accountId) {
    socketWebUi {
      updatePassword(input: $input) {
        passwordStatus {
          passwordStatus
        }
      }
    }
  }
}`

const uncertainOutcome = "the Cato API did not confirm the password update. Check the Socket before attempting another rotation"

var errUnconfirmed = errors.New(uncertainOutcome)

type updatePasswordResponse struct {
	Data struct {
		NetworkConfig struct {
			SocketWebUI struct {
				UpdatePassword struct {
					PasswordStatus struct {
						State string `json:"passwordStatus"`
					} `json:"passwordStatus"`
				} `json:"updatePassword"`
			} `json:"socketWebUi"`
		} `json:"networkConfig"`
	} `json:"data"`
	Errors []struct {
		Extensions struct {
			Code string `json:"code"`
		} `json:"extensions"`
	} `json:"errors"`
}

func (a *updatePasswordAction) updatePassword(ctx context.Context, socketID, currentPassword, newPassword string) error {
	body, err := json.Marshal(map[string]any{
		"operationName": "SocketWebUiUpdatePassword",
		"query":         updatePasswordMutation,
		"variables": map[string]any{
			"accountId": a.service.AccountID(),
			"input": map[string]any{
				"socket":          map[string]string{"by": "ID", "input": socketID},
				"currentPassword": currentPassword,
				"newPassword":     newPassword,
			},
		},
	})
	if err != nil {
		return errors.New("could not encode the Socket password update")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.service.BaseURL, bytes.NewReader(body))
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil {
		return errors.New("the provider requires a valid HTTPS API endpoint for Socket password updates")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", a.userAgent)
	req.Header.Set("x-api-key", a.service.Token)
	req.Header.Set("x-account-id", a.service.AccountID())

	// The shared SDK transport dumps GraphQL bodies and retries some requests.
	// Send this non-idempotent mutation without either behavior.
	req.GetBody = nil
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return errUnconfirmed
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("the Cato API denied access. Check the API credentials and Socket WebUI permissions")
	case http.StatusOK:
		// GraphQL application errors are usually returned with HTTP 200.
	default:
		return errUnconfirmed
	}

	const maxResponseBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes {
		return errUnconfirmed
	}
	var result updatePasswordResponse
	if err := json.Unmarshal(data, &result); err != nil {
		return errUnconfirmed
	}
	if len(result.Errors) != 0 {
		return updatePasswordError(result.Errors[0].Extensions.Code)
	}
	if result.Data.NetworkConfig.SocketWebUI.UpdatePassword.PasswordStatus.State == "" {
		return errUnconfirmed
	}
	return nil
}

func updatePasswordError(code string) error {
	// Map known codes to fixed messages because the API may echo an input value.
	switch code {
	case "WRONG_CURRENT_PASSWORD":
		return errors.New("the current Socket WebUI password is incorrect")
	case "PASSWORD_POLICY_REJECTED":
		return errors.New("the new password does not meet the Socket password policy")
	case "INVALID_INPUT", "INVALID_SOCKET_REFERENCE":
		return errors.New("the Cato API rejected the Socket password update input")
	case "SOCKET_NOT_FOUND", "SOCKET_NOT_REGISTERED":
		return errors.New("the Socket ID must identify a registered Socket in the configured account")
	case "PASSWORD_MANAGEMENT_DISABLED":
		return errors.New("centralized password management is unavailable for this Socket")
	default:
		return errUnconfirmed
	}
}
