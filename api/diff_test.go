package api

import (
	"fmt"
	"strings"
	"testing"
)

func list(names ...string) SessionList {
	var all []Session
	for index, name := range names {
		all = append(all, Session{ShortID: fmt.Sprintf("s%d", index+1), Name: name})
	}
	return SessionList{All: all}
}

func TestDiffNamesEachChange(t *testing.T) {
	before := list("alpha", "beta")
	after := list("alpha", "beta renamed")
	after.All = append(after.All[1:], Session{ShortID: "s3", Name: "gamma"})
	after.Warnings = []string{"init.lua: syntax error"}
	var got []string
	for _, event := range Diff(before, after) {
		described := event.Type
		if event.Session != nil {
			described += " " + event.Session.ShortID
		}
		got = append(got, described)
	}
	want := "session.removed s1,session.changed s2,session.added s3,list.changed"
	if strings.Join(got, ",") != want {
		t.Fatalf("events=%q want %s", got, want)
	}
	if len(Diff(after, after)) != 0 {
		t.Fatal("an unchanged list made events")
	}
}
