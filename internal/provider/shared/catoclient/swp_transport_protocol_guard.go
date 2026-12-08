package catoclient

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	clientv2 "github.com/Yamashou/gqlgenc/clientv2"
)

// swpRuleInputVariableNames are the GraphQL variable names whose nested
// rule object must never carry a transportProtocol field on the wire.
var swpRuleInputVariableNames = []string{
	"siteWebProxyAddRuleInput",
	"siteWebProxyUpdateRuleInput",
}

// stripSWPTransportProtocol is a request interceptor that removes the
// `transportProtocol` field from the Site Web Proxy add/update rule input in
// the outgoing GraphQL request body, if it is ever present.
//
// Background: the deployed fe-api backend rejects this field with
// "Unsupported field [addRule]" at path
// policy.siteWebProxy.addRule.input.rule.transportProtocol
// (DOWNSTREAM_SERVICE_ERROR), while newer gateway schemas advertise it. The
// resource schema does not expose transportProtocol, so the provider must
// guarantee it is never serialized — including after a future cato-go-sdk
// regeneration picks the field up from the public schema (a non-nullable
// field with a schema default would be generated as a value field that always
// serializes). As of cato-go-sdk v1.3.2 the field does not exist in the input
// structs at all, so this interceptor is a no-op passthrough today; it is
// defense-in-depth for the known gateway/fe-api schema skew tracked in
// test_data/acctest_timings.json ("backend rejects transportProtocol on
// addRule").
//
// The body is only re-serialized when the field is actually found; otherwise
// the original bytes are restored untouched.
func stripSWPTransportProtocol(
	ctx context.Context,
	req *http.Request,
	gqlInfo *clientv2.GQLRequestInfo,
	res any,
	next clientv2.RequestInterceptorFunc,
) error {
	if req == nil || req.Body == nil {
		return next(ctx, req, gqlInfo, res)
	}

	raw, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return err
	}

	if cleaned, changed := stripTransportProtocolFromBody(raw); changed {
		raw = cleaned
	}

	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.ContentLength = int64(len(raw))
	bodyCopy := raw
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(bodyCopy)), nil
	}

	return next(ctx, req, gqlInfo, res)
}

// stripTransportProtocolFromBody removes variables.<swp rule input>.rule.transportProtocol
// from a JSON GraphQL request body. It returns the (possibly rewritten) body
// and whether a rewrite happened. Any body that does not match the expected
// shape is left untouched.
func stripTransportProtocolFromBody(raw []byte) ([]byte, bool) {
	// Fast path: nothing to do unless the key appears somewhere in the body.
	if !bytes.Contains(raw, []byte(`"transportProtocol"`)) {
		return raw, false
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // preserve number formatting (IDs, ports) on re-marshal

	var payload map[string]any
	if err := dec.Decode(&payload); err != nil {
		return raw, false
	}

	vars, ok := payload["variables"].(map[string]any)
	if !ok {
		return raw, false
	}

	changed := false
	for _, name := range swpRuleInputVariableNames {
		input, ok := vars[name].(map[string]any)
		if !ok {
			continue
		}
		rule, ok := input["rule"].(map[string]any)
		if !ok {
			continue
		}
		if _, present := rule["transportProtocol"]; present {
			delete(rule, "transportProtocol")
			changed = true
		}
	}
	if !changed {
		return raw, false
	}

	cleaned, err := json.Marshal(payload)
	if err != nil {
		return raw, false
	}
	return cleaned, true
}
