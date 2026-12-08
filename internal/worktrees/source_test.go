package worktrees

import (
	"errors"
	"testing"
)

func TestPullRequestInputMustNameTheSelectedRepo(t *testing.T) {
	for _, test := range []struct {
		input, origin string
		want          int
	}{
		{"42", "", 42},
		{"#42", "", 42},
		{"https://github.com/owner/app/pull/42/files", "git@github.com:Owner/app.git", 42},
		{"https://github.com/owner/app/pull/42?tab=files", "https://github.com/owner/app.git", 42},
		{"https://github.com/owner/other/pull/42", "https://github.com/owner/app.git", 0},
		{"https://github.com/owner/app/pull/42", "https://other.test/owner/app.git", 0},
		{"https://github.com.evil.test/owner/app/pull/42", "https://github.com/owner/app.git", 0},
		{"https://github.com/owner/app/issues/42", "https://github.com/owner/app.git", 0},
		{"-1", "", 0},
	} {
		got, err := prNumber(test.input, test.origin)
		if got != test.want || (test.want == 0 && !errors.Is(err, ErrBadSource)) || (test.want != 0 && err != nil) {
			t.Errorf("prNumber(%q, %q) = %d, %v; want %d", test.input, test.origin, got, err, test.want)
		}
	}
}
