package workersai

import (
	"testing"

	pool "github.com/aleemkin/reka/internal/speech/workersai/accounts"
)

func testAccounts(names ...string) []pool.Account {
	var out []pool.Account
	for i, name := range names {
		out = append(out, pool.Account{Name: name, AccountID: string(rune('a'+i)) + "0000000000000000000000000000000", APIToken: "token-" + name, Weight: 1})
	}
	return out
}

func mustClient(t *testing.T, url string, names ...string) *Client {
	t.Helper()
	c, err := NewClient(testAccounts(names...), url)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
