package git

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func FuzzTrackedPatchOwnership(f *testing.F) {
	f.Add("link\nname", "file with space", "diff --git a/b b/b", true)
	f.Add("a", "b", "", false)
	f.Fuzz(func(t *testing.T, a, b, text string, typeChange bool) {
		if a == "" || b == "" || a == b || strings.ContainsRune(a+b, '\x00') {
			return
		}
		body := "+old:" + strings.ReplaceAll(text, "\n", "\n+")
		section := func(path, patch string) string {
			return "diff --git " + strconv.Quote("a/"+path) + " " + strconv.Quote("b/"+path) + "\n" + patch
		}
		status := "M"
		parts := []string{section(a, body)}
		want := body
		if typeChange {
			status = "T"
			parts = append(parts, section(a, "+new type"))
			want += "\n+new type"
		}
		parts = append(parts, section(b, "+next file"))
		meta := fmt.Sprintf(":100644 100644 abc def %s\x00%s\x00:100644 100644 abc def M\x00%s\x00\x00", status, a, b)
		got, err := trackedChanges(meta + strings.Join(parts, "\n"))
		if err != nil || len(got) != 2 || got[0].Path != a || got[0].Patch != want || got[1].Path != b || got[1].Patch != "+next file" {
			t.Fatalf("patch ownership: got %+v, %v", got, err)
		}
		for i := range parts {
			incomplete := slices.Delete(slices.Clone(parts), i, i+1)
			if _, err := trackedChanges(meta + strings.Join(incomplete, "\n")); err == nil {
				t.Fatalf("accepted missing section %d", i)
			}
		}
		if _, err := trackedChanges(":100644 100644 abc def M\x00" + a + "\x00\x00"); err == nil {
			t.Fatal("accepted a single record without its patch")
		}
		if _, err := trackedChanges(strings.TrimSuffix(meta, "\x00") + strings.Join(parts, "\n")); err == nil {
			t.Fatal("accepted a missing metadata separator")
		}
	})
}
