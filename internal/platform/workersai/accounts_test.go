package workersai

import (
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
