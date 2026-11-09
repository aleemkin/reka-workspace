package accounts

import (
	"strings"
	"testing"
)

const validID = "0123456789abcdef0123456789abcdef"

func TestParseRejectsInvalidPools(t *testing.T) {
	cases := map[string]string{
		"empty":         `[]`,
		"unknown field": `[{"name":"a","accountId":"` + validID + `","apiToken":"t","label":"x"}]`,
		"bad id":        `[{"name":"a","accountId":"abc","apiToken":"t"}]`,
		"missing token": `[{"name":"a","accountId":"` + validID + `"}]`,
		"duplicate":     `[{"name":"a","accountId":"` + validID + `","apiToken":"t"},{"name":"a","accountId":"` + strings.Repeat("b", 32) + `","apiToken":"t"}]`,
		"same account":  `[{"name":"a","accountId":"` + validID + `","apiToken":"t"},{"name":"b","accountId":"` + validID + `","apiToken":"t"}]`,
	}
	for name, input := range cases {
		if _, err := Parse([]byte(input), true); err == nil {
			t.Errorf("%s: expected rejection", name)
		} else if strings.Contains(err.Error(), "\"t\"") {
			t.Errorf("%s: error must not echo tokens: %v", name, err)
		}
	}
}
