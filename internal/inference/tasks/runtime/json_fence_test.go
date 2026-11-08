package llm

import "testing"

func TestUnwrapJSONFence(t *testing.T) {
	cases := []struct{ in, want string }{
		{"```json\n{\"a\":1}\n```", `{"a":1}`},
		{"  ```JSON\n{\"a\":1}\n```  \n", `{"a":1}`},
		{"```\n{\"a\":1}\n```", `{"a":1}`},
		{"{\"a\":\"contains ``` inside\"}", "{\"a\":\"contains ``` inside\"}"},
		{"Here it is:\n```json\n{\"a\":1}\n```", "Here it is:\n```json\n{\"a\":1}\n```"},
		{"```json\n{\"a\":1}\n```\nextra\n```", "```json\n{\"a\":1}\n```\nextra\n```"},
		{"```python\n{\"a\":1}\n```", "```python\n{\"a\":1}\n```"},
		{"```json {\"a\":1}```", "```json {\"a\":1}```"},
		{`{"a":1}`, `{"a":1}`},
	}
	for _, c := range cases {
		if got := string(UnwrapJSONFence([]byte(c.in))); got != c.want {
			t.Errorf("UnwrapJSONFence(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
