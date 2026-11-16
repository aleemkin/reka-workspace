package chart_test

import "testing"

func TestCoreCanUseChatGPTWithoutGivingInferenceItsCredentials(t *testing.T) {
	resources := rendered(t, false)
	for _, role := range []string{"api", "worker"} {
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
	secret := resources["Secret/reka-core-config"]["stringData"].(map[string]any)
	if secret["CHATGPT_CREDENTIAL_KEY"] != "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=" {
		t.Fatal("ChatGPT key was not projected")
	}
}

func TestReleaseDownloadsUseAnExistingReadOnlyVolume(t *testing.T) {
	resources := rendered(t, false, "--set", "core.downloadsClaim=reka-releases")
	pod := resources["Deployment/reka-api"]["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	container := pod["containers"].([]any)[0].(map[string]any)
	if env(container)["DOWNLOAD_DIRECTORY"] != "/downloads" {
		t.Fatal("download directory missing")
	}
	mounted := false
	for _, raw := range container["volumeMounts"].([]any) {
		mount := raw.(map[string]any)
		if mount["name"] == "downloads" {
			mounted = mount["mountPath"] == "/downloads" && mount["readOnly"] == true
		}
	}
	if !mounted {
		t.Fatal("release volume must be read-only")
	}
	for _, raw := range pod["volumes"].([]any) {
		volume := raw.(map[string]any)
		if volume["name"] == "downloads" {
			claim := volume["persistentVolumeClaim"].(map[string]any)
			if claim["claimName"] == "reka-releases" && claim["readOnly"] == true {
				return
			}
		}
	}
	t.Fatal("release PVC missing")
}
