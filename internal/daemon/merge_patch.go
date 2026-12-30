package daemon

import (
	"bytes"
	"encoding/json"
)

// mergePatch applies patch to target as RFC 7386 says: an object's fields are
// merged into the target's, a null removes a field, and any other value
// replaces what was there.
func mergePatch(target, patch json.RawMessage) (json.RawMessage, error) {
	var changes map[string]json.RawMessage
	if !isObject(patch) || json.Unmarshal(patch, &changes) != nil {
		return patch, nil
	}
	fields := map[string]json.RawMessage{}
	if isObject(target) {
		if err := json.Unmarshal(target, &fields); err != nil {
			return nil, err
		}
	}
	for name, change := range changes {
		if bytes.Equal(bytes.TrimSpace(change), []byte("null")) {
			delete(fields, name)
			continue
		}
		merged, err := mergePatch(fields[name], change)
		if err != nil {
			return nil, err
		}
		fields[name] = merged
	}
	return json.Marshal(fields)
}

func isObject(value json.RawMessage) bool {
	trimmed := bytes.TrimSpace(value)
	return len(trimmed) > 0 && trimmed[0] == '{'
}
