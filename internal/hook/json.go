package hook

import (
	"encoding/json"
	"fmt"
)

// JSONObject is a setting whose keys belong to a client, not the daemon.
type JSONObject json.RawMessage

// EmptyJSONArray distinguishes an explicit JSON array from an empty Lua table.
type EmptyJSONArray struct{}

func decodeJSONObject(path string, value Value) (JSONObject, error) {
	if list, ok := value.([]Value); ok && len(list) == 0 {
		value = map[string]Value{}
	}
	object, ok := value.(map[string]Value)
	if !ok {
		return nil, &DecodeError{Path: path, Message: "want a table of named fields"}
	}
	data, err := jsonData(path, object)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(data)
	if err != nil {
		return nil, &DecodeError{Path: path, Message: err.Error(), Err: err}
	}
	return body, nil
}

func jsonData(path string, value Value) (Value, error) {
	switch value := value.(type) {
	case bool, string, float64:
		return value, nil
	case EmptyJSONArray:
		return []Value{}, nil
	case map[string]Value:
		result := make(map[string]Value, len(value))
		for _, key := range sortedKeys(value) {
			item, err := jsonData(path+"."+key, value[key])
			if err != nil {
				return nil, err
			}
			result[key] = item
		}
		return result, nil
	case []Value:
		if len(value) == 0 {
			return map[string]Value{}, nil
		}
		result := make([]Value, len(value))
		for index, entry := range value {
			item, err := jsonData(fmt.Sprintf("%s[%d]", path, index+1), entry)
			if err != nil {
				return nil, err
			}
			result[index] = item
		}
		return result, nil
	default:
		return nil, &DecodeError{Path: path, Message: fmt.Sprintf("want JSON data, not %s", describe(value))}
	}
}
