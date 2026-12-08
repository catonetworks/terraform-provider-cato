//go:build acctest

package acc

import (
	"net/http"
	"net/http/httptest"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	"github.com/stretchr/testify/require"
)

func TestGetGlobalIPRangesUsesConfiguredFixtures(t *testing.T) {
	originalVars, originalClient := cmaVars, catoClient
	t.Cleanup(func() { cmaVars, catoClient = originalVars, originalClient })
	refs := []Ref{{Name: "existing-range", ID: "configured-id"}}
	cmaVars = CMAVars{resGlobalIPRanges: refs}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		http.Error(w, "fixture discovery must not call the API", http.StatusBadRequest)
	}))
	defer server.Close()
	var err error
	catoClient, err = cato.New(server.URL, "test-token", "test-account", nil, nil)
	require.NoError(t, err)
	require.Equal(t, refs, GetGlobalIPRanges(t))
	require.Zero(t, requests)
}
