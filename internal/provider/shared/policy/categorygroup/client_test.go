package categorygroup

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
	"github.com/stretchr/testify/require"
)

func TestApplicationWireFields(t *testing.T) {
	t.Parallel()
	const query = `mutation rule { policy { rules {
		source { group { id name } }
		application { customCategory { id name } group { id name } }
		exceptions { name application { group { id name } } }
	} } }`
	const category = `{"by":"ID","input":"cat"}`
	const group = `{"by":"NAME","input":"Advanced"}`
	for _, tc := range []struct {
		name, input, want string
		update, clear     bool
	}{
		{"legacy create", `{"customCategory":[` + category + `],"group":null}`, `{"customCategory":[` + category + `]}`, false, false},
		{"group create", `{"customCategory":null,"group":[` + group + `]}`, `{"group":[` + group + `]}`, false, false},
		{"clear group on update", `{}`, `{"group":[]}`, true, true},
		{"clear legacy category on update", `{"customCategory":[]}`, `{"customCategory":[]}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			variables := json.RawMessage(`{"input":{"rule":{"application":` + tc.input + `,
				"exceptions":[{"application":{"customCategory":[],"group":[` + group + `]}}]}}}`)
			raw, err := json.Marshal(map[string]any{"variables": variables, "query": query})
			require.NoError(t, err)
			request := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
			info := clientv2.NewGQLRequestInfo(&clientv2.Request{Query: query})
			err = ApplicationWireFields("input", tc.update, tc.clear, nil)(t.Context(), request, info, nil,
				func(_ context.Context, req *http.Request, gql *clientv2.GQLRequestInfo, _ any) error {
					defer func() { require.NoError(t, req.Body.Close()) }()
					var body struct {
						Query     string
						Variables map[string]struct {
							Rule struct {
								Application json.RawMessage
								Exceptions  []struct{ Application json.RawMessage }
							}
						}
					}
					require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					require.Equal(t, gql.Request.Query, body.Query)
					require.Equal(t, 1, strings.Count(body.Query, "group {"), "source group must still be selected")
					rule := body.Variables["input"].Rule
					require.JSONEq(t, tc.want, string(rule.Application))
					require.JSONEq(t, `{"group":[`+group+`]}`, string(rule.Exceptions[0].Application))
					return nil
				})
			require.NoError(t, err)
		})
	}
}
