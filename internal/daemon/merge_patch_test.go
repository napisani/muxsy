package daemon

import (
	"encoding/json"
	"testing"
)

// The cases of RFC 7386, appendix A.
func TestMergePatchFollowsTheRFCsOwnExamples(t *testing.T) {
	t.Parallel()
	for _, example := range []struct{ target, patch, want string }{
		{`{"a":"b"}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"b"}`, `{"b":"c"}`, `{"a":"b","b":"c"}`},
		{`{"a":"b"}`, `{"a":null}`, `{}`},
		{`{"a":"b","b":"c"}`, `{"a":null}`, `{"b":"c"}`},
		{`{"a":["b"]}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"c"}`, `{"a":["b"]}`, `{"a":["b"]}`},
		{`{"a":{"b":"c"}}`, `{"a":{"b":"d","c":null}}`, `{"a":{"b":"d"}}`},
		{`{"a":[{"b":"c"}]}`, `{"a":[1]}`, `{"a":[1]}`},
		{`["a","b"]`, `["c","d"]`, `["c","d"]`},
		{`{"a":"b"}`, `["c"]`, `["c"]`},
		{`{"a":"foo"}`, `null`, `null`},
		{`{"a":"foo"}`, `"bar"`, `"bar"`},
		{`{"e":null}`, `{"a":1}`, `{"a":1,"e":null}`},
		{`[1,2]`, `{"a":"b","c":null}`, `{"a":"b"}`},
		{`{}`, `{"a":{"bb":{"ccc":null}}}`, `{"a":{"bb":{}}}`},
	} {
		got, err := mergePatch(json.RawMessage(example.target), json.RawMessage(example.patch))
		if err != nil {
			t.Errorf("%s merged with %s: %v", example.target, example.patch, err)
			continue
		}
		var merged, want any
		if json.Unmarshal(got, &merged) != nil || json.Unmarshal([]byte(example.want), &want) != nil {
			t.Fatalf("%s merged with %s is not JSON: %s", example.target, example.patch, got)
		}
		if a, b := mustJSON(t, merged), mustJSON(t, want); a != b {
			t.Errorf("%s merged with %s = %s, want %s", example.target, example.patch, a, b)
		}
	}
}

// mustJSON is value in JSON's canonical field order, for comparing.
//
// CONTRACT: json.Marshal takes any value.
func mustJSON(t *testing.T, value any) string {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
