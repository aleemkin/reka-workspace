package workersai

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const validID = "0123456789abcdef0123456789abcdef"

func TestParseNormalizesAndDefaults(t *testing.T) {
	accounts, err := Parse([]byte(`[{"name":"primary","accountId":"0123456789ABCDEF0123456789ABCDEF","apiToken":" token "}]`), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := accounts[0]; got.AccountID != validID || got.APIToken != "token" || got.Weight != 1 || got.DailyNeuronLimit != 0 {
		t.Fatalf("unexpected account: %+v", got)
	}
}

func TestParseAllowsMissingTokenWhenNotDispatching(t *testing.T) {
	if _, err := Parse([]byte(`[{"name":"primary","accountId":"`+validID+`"}]`), false); err != nil {
		t.Fatal(err)
	}
}

func TestParseRejectsInvalidPools(t *testing.T) {
	cases := map[string]string{
		"empty":         `[]`,
		"not array":     `{"accounts":[]}`,
		"unknown field": `[{"name":"a","accountId":"` + validID + `","apiToken":"t","label":"x"}]`,
		"bad id":        `[{"name":"a","accountId":"abc","apiToken":"t"}]`,
		"bad name":      `[{"name":"Primary Account","accountId":"` + validID + `","apiToken":"t"}]`,
		"missing token": `[{"name":"a","accountId":"` + validID + `"}]`,
		"duplicate":     `[{"name":"a","accountId":"` + validID + `","apiToken":"t"},{"name":"a","accountId":"` + strings.Repeat("b", 32) + `","apiToken":"t"}]`,
		"same account":  `[{"name":"a","accountId":"` + validID + `","apiToken":"t"},{"name":"b","accountId":"` + validID + `","apiToken":"t"}]`,
		"bad weight":    `[{"name":"a","accountId":"` + validID + `","apiToken":"t","weight":-1}]`,
		"bad limit":     `[{"name":"a","accountId":"` + validID + `","apiToken":"t","dailyNeuronLimit":-5}]`,
	}
	for name, input := range cases {
		if _, err := Parse([]byte(input), true); err == nil {
			t.Errorf("%s: expected rejection", name)
		} else if strings.Contains(err.Error(), "\"t\"") {
			t.Errorf("%s: error must not echo tokens: %v", name, err)
		}
	}
}

func TestLoadFileUsesCanonicalSecrets(t *testing.T) {
	yamlPool := "secrets:\n  unrelatedSecret: retained\n  workersAIAccounts:\n    - name: primary\n      accountId: " + validID + "\n      apiToken: token\n      weight: 2\n      dailyNeuronLimit: 500\n"
	jsonPool := `[{"name":"primary","accountId":"` + validID + `","apiToken":"token","weight":2,"dailyNeuronLimit":500}]`
	expected, err := Parse([]byte(jsonPool), true)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"secrets.yaml": yamlPool, "accounts.json": jsonPool} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := LoadFile(path, true)
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("%s: account projection differs: %v", name, err)
		}
	}
	for name, data := range map[string]string{
		"missing pool":          "secrets: {unrelatedSecret: retained}",
		"invalid YAML":          "secrets: [token-sensitive",
		"unknown account field": yamlPool + "      typo: token-sensitive\n",
		"invalid token":         strings.Replace(yamlPool, "apiToken: token", "apiToken: token-sensitive invalid", 1),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "secrets.yaml")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadFile(path, true)
			if err == nil || strings.Contains(err.Error(), "token-sensitive") {
				t.Fatal("invalid configuration must fail without exposing secret values")
			}
		})
	}
}
