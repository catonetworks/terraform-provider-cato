//go:build acctest

package acc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	cato "github.com/catonetworks/cato-go-sdk"
	"github.com/stretchr/testify/require"

	"github.com/catonetworks/terraform-provider-cato/internal/accmock"
)

func TestGetGlobalIPRangesReusesExistingFixtures(t *testing.T) {
	originalVars, originalClient, originalRefs, originalMock := cmaVars, catoClient, resourceRefs, accmock.ACCMockActive
	t.Cleanup(func() {
		cmaVars, catoClient, resourceRefs, accmock.ACCMockActive = originalVars, originalClient, originalRefs, originalMock
	})
	for _, existing := range []int{0, 2, 3} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			cmaVars = CMAVars{resGlobalIPRanges: {{Name: "stale", ID: "stale-id"}}}
			resourceRefs = make(map[string][]Ref)
			accmock.ACCMockActive = false
			var reads, writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Query     string         `json:"query"`
					Variables map[string]any `json:"variables"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(request.Query, "mutation") {
					writes.Add(1)
					inputs := request.Variables["input"].([]any)
					if len(inputs) != 3-existing {
						t.Errorf("created %d ranges; want %d", len(inputs), 3-existing)
					}
					items := []map[string]string{}
					for i, raw := range inputs {
						input := raw.(map[string]any)
						if !strings.HasPrefix(input["ipRange"].(string), "10.") {
							t.Errorf("fixed range can collide: %v", input["ipRange"])
						}
						items = append(items, map[string]string{"id": fmt.Sprintf("created-%d", i), "name": input["name"].(string)})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"object": map[string]any{"createGlobalIpRangeBulk": map[string]any{"globalIpRange": items}}}})
				} else {
					reads.Add(1)
					items := []map[string]string{}
					for i := 0; i < existing; i++ {
						items = append(items, map[string]string{"id": fmt.Sprintf("existing-%d", i), "name": fmt.Sprintf("renamed-%d", i)})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"object": map[string]any{"globalIpRangeList": map[string]any{"items": items}}}})
				}
			}))
			defer server.Close()
			var err error
			catoClient, err = cato.New(server.URL, "test-token", "test-account", nil, nil)
			require.NoError(t, err)
			refs := GetGlobalIPRanges(t)
			require.Len(t, refs, 3)
			require.NotEqual(t, "stale-id", refs[0].ID)
			require.Equal(t, refs, GetGlobalIPRanges(t))
			require.EqualValues(t, 1, reads.Load())
			expectedWrites := 0
			if existing < 3 {
				expectedWrites = 1
			}
			require.EqualValues(t, expectedWrites, writes.Load())
		})
	}
}
