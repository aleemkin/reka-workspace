package chart_test

import "testing"

func TestCoreCanUseChatGPTWithoutGivingInferenceItsCredentials(t *testing.T) {
	resources := rendered(t)
	for _, role := range []string{"api", "learning"} {
		policy := resources["NetworkPolicy/reka-"+role]["spec"].(map[string]any)
		https := false
		for _, raw := range policy["egress"].([]any) {
			rule := raw.(map[string]any)
			public := false
			for _, rawPeer := range rule["to"].([]any) {
				if block, ok := rawPeer.(map[string]any)["ipBlock"].(map[string]any); ok && block["cidr"] == "0.0.0.0/0" {
					public = true
					if len(block["except"].([]any)) == 0 {
						t.Fatal("HTTPS egress must exclude private ranges")
					}
				}
			}
			for _, rawPort := range rule["ports"].([]any) {
				port := rawPort.(map[string]any)
				if public && port["port"] == 443 && port["protocol"] == "TCP" {
					https = true
				}
			}
		}
		if !https {
			t.Fatalf("%s cannot reach ChatGPT", role)
		}
	}
	secret := resources["Secret/reka-learning-key"]["stringData"].(map[string]any)
	if secret["CHATGPT_CREDENTIAL_KEY"] != "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=" {
		t.Fatal("ChatGPT key was not projected")
	}
}
