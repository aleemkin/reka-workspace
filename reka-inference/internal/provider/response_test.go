package provider

import "testing"

func TestNormalizeJSON(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{" \n```json\n{\"a\":1}\n``` \n", `{"a":1}`},
		{"```\n[]\n```", "[]"},
		{"```json\n{\"code\":\"```go\"}\n```", "{\"code\":\"```go\"}"},
		{"```JSON\r\n{}\r\n```", "{}"},
		{"```json\n{}", "```json\n{}"},
		{"prose\n```json\n{}\n```", "prose\n```json\n{}\n```"},
		{"```python\n{}\n```", "```python\n{}\n```"},
		{"```json\n{}\n```\nextra", "```json\n{}\n```\nextra"},
	} {
		if got := NormalizeJSON(tc.input); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
