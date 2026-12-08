package quickjump

import "strings"

const Keys = "fjdkslgheirutycnvmowa;qp"

// AssignStable preserves every prior ID-to-tag assignment and assigns the
// earliest unused ergonomic tag to each new ID. Keeping removed IDs reserved
// prevents an active filter from unexpectedly selecting a new session.
func AssignStable(sessionIDs []string, prior map[string]string) map[string]string {
	result := make(map[string]string, len(prior)+len(sessionIDs))
	used := make(map[string]bool, len(prior)+len(sessionIDs))
	for id, existing := range prior {
		result[id] = existing
		used[existing] = true
	}

	length, index := 2, 0
	for _, id := range sessionIDs {
		if _, exists := result[id]; exists {
			continue
		}
		for {
			capacity := 1
			for range length {
				capacity *= len(Keys)
			}
			if index >= capacity {
				length++
				index = 0
				continue
			}
			candidate := tag(index, length)
			index++
			if used[candidate] {
				continue
			}
			result[id] = candidate
			used[candidate] = true
			break
		}
	}
	return result
}

// maxTag is longer than any tag AssignStable gives a few thousand sessions.
const maxTag = 4

// Valid reports whether tag is one AssignStable could have given.
func Valid(tag string) bool {
	if len(tag) < 2 || len(tag) > maxTag {
		return false
	}
	for _, key := range tag {
		if !strings.ContainsRune(Keys, key) {
			return false
		}
	}
	return true
}

func tag(index, length int) string {
	characters := make([]byte, length)
	for position := length - 1; position >= 0; position-- {
		characters[position] = Keys[index%len(Keys)]
		index /= len(Keys)
	}
	return string(characters)
}
