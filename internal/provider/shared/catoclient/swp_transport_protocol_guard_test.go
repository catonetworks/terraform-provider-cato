package catoclient

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestStripTransportProtocolFromBody_RemovesFieldFromAddInput(t *testing.T) {
	body := []byte(`{"query":"mutation policySiteWebProxyAddRule($accountId: ID!){}","variables":{"accountId":"15412","siteWebProxyPolicyMutationInput":null,"siteWebProxyAddRuleInput":{"rule":{"name":"no-auth-proxy","port":8001,"transportProtocol":"TCP","allowedDestinationProtocol":"BOTH"}}},"operationName":"policySiteWebProxyAddRule"}`)

	cleaned, changed := stripTransportProtocolFromBody(body)
	if !changed {
		t.Fatalf("expected body to be rewritten")
	}

	var payload map[string]any
	if err := json.Unmarshal(cleaned, &payload); err != nil {
		t.Fatalf("cleaned body is not valid JSON: %v", err)
	}
	rule := payload["variables"].(map[string]any)["siteWebProxyAddRuleInput"].(map[string]any)["rule"].(map[string]any)
	if _, present := rule["transportProtocol"]; present {
		t.Fatalf("transportProtocol still present after strip: %s", cleaned)
	}
	if rule["name"] != "no-auth-proxy" {
		t.Fatalf("unrelated field lost: %s", cleaned)
	}
	if rule["port"] != json.Number("8001") && rule["port"] != float64(8001) {
		t.Fatalf("port value mangled: %#v", rule["port"])
	}
	if rule["allowedDestinationProtocol"] != "BOTH" {
		t.Fatalf("allowedDestinationProtocol lost: %s", cleaned)
	}
}

func TestStripTransportProtocolFromBody_RemovesFieldFromUpdateInput(t *testing.T) {
	body := []byte(`{"query":"mutation","variables":{"siteWebProxyUpdateRuleInput":{"id":"abc","rule":{"transportProtocol":null,"enabled":true}}}}`)

	cleaned, changed := stripTransportProtocolFromBody(body)
	if !changed {
		t.Fatalf("expected body to be rewritten")
	}
	var payload map[string]any
	if err := json.Unmarshal(cleaned, &payload); err != nil {
		t.Fatalf("cleaned body is not valid JSON: %v", err)
	}
	rule := payload["variables"].(map[string]any)["siteWebProxyUpdateRuleInput"].(map[string]any)["rule"].(map[string]any)
	if _, present := rule["transportProtocol"]; present {
		t.Fatalf("transportProtocol still present after strip: %s", cleaned)
	}
	if rule["enabled"] != true {
		t.Fatalf("unrelated field lost: %s", cleaned)
	}
}

func TestStripTransportProtocolFromBody_NoopWhenFieldAbsent(t *testing.T) {
	body := []byte(`{"query":"mutation","variables":{"siteWebProxyAddRuleInput":{"rule":{"name":"x","port":8001}}}}`)

	cleaned, changed := stripTransportProtocolFromBody(body)
	if changed {
		t.Fatalf("expected no rewrite")
	}
	if !bytes.Equal(cleaned, body) {
		t.Fatalf("body bytes must be untouched when field absent")
	}
}

func TestStripTransportProtocolFromBody_NoopOnUnexpectedShape(t *testing.T) {
	for _, body := range []string{
		`not json at all`,
		`{"variables":null}`,
		`{"variables":{"siteWebProxyAddRuleInput":"string-not-object"}}`,
		`{"variables":{"siteWebProxyAddRuleInput":{"rule":["transportProtocol"]}}}`,
		// transportProtocol appears, but outside the guarded inputs — leave alone.
		`{"variables":{"someOtherInput":{"rule":{"transportProtocol":"TCP"}}}}`,
	} {
		cleaned, changed := stripTransportProtocolFromBody([]byte(body))
		if changed {
			t.Fatalf("expected no rewrite for %q", body)
		}
		if string(cleaned) != body {
			t.Fatalf("body bytes must be untouched for %q", body)
		}
	}
}
