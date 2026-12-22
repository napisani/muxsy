package vcs

import (
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
)

const MaxSourceBytes = 1 << 20

type FileSource interface {
	OpenFiles(context.Context, string) (FileCheckout, error)
}

// FileCheckout holds the same directory open through eligibility checks and reads.
type FileCheckout interface {
	Identity() string
	Close() error
	Paths(ctx context.Context, exact string) ([]string, error)
	Page(ctx context.Context, query FileQuery) (FilePage, error)
	// Walk streams candidates, not verified files. Only Text may disclose contents.
	Walk(ctx context.Context, scope string, visit func(string) error) error
	Text(path string) (FileText, error)
}

type FileText struct {
	Data      []byte
	BytesRead int
}

var rcFile = regexp.MustCompile(`^\.\w*rc$`)

func FileKind(name string) string {
	lower := strings.ToLower(name)
	for _, mark := range []string{".test.", "_test.", ".test_", "_test_", ".spec.", "_spec.", ".spec_", "_spec_"} {
		if strings.Contains(lower, mark) {
			return "Tests"
		}
	}
	docs := false
	for {
		dir, file, more := strings.Cut(lower, "/")
		if !more {
			break
		}
		switch dir {
		case "test", "tests", "__tests__", "testdata":
			return "Tests"
		case "doc", "docs":
			docs = true
		}
		lower = file
	}
	if docs {
		return "Docs"
	}
	switch path.Ext(lower) {
	case ".md", ".mdx", ".rst", ".adoc":
		return "Docs"
	case ".yaml", ".yml", ".toml", ".json", ".ini", ".lock":
		return "Config"
	}
	if lower == "makefile" || lower == "dockerfile" || strings.HasPrefix(lower, ".") && rcFile.MatchString(lower) {
		return "Config"
	}
	return "Implementation"
}

// nil means unrestricted; an explicit empty selection matches nothing.
type FileKinds []string

var fileKinds = [...]string{"Tests", "Docs", "Config", "Implementation"}

func NewKindCounts() map[string]int {
	counts := make(map[string]int, len(fileKinds))
	for _, kind := range fileKinds {
		counts[kind] = 0
	}
	return counts
}

func (k FileKinds) Valid() bool {
	if len(k) > len(fileKinds) {
		return false
	}
	for i, kind := range k {
		if !slices.Contains(fileKinds[:], kind) || slices.Contains(k[:i], kind) {
			return false
		}
	}
	return true
}

func (k FileKinds) Includes(path string) bool {
	return k == nil || slices.Contains(k, FileKind(path))
}

type FileQuery struct {
	Kinds      FileKinds
	CountKinds bool
	Directory  string
	Find       *string
	Offset     int
}

type FilePage struct {
	KindCounts         map[string]int
	Paths, Directories []string
	Next               int
}

type FileSearch struct {
	Pattern          *regexp.Regexp
	include, exclude *regexp.Regexp
}

func NewFileSearch(query, include, exclude string, regex, sensitive bool) (FileSearch, error) {
	if query == "" || len(query) > 512 || len(include)+len(exclude) > 512 {
		return FileSearch{}, errors.New("enter a query and limit the query and filters to 512 bytes each")
	}
	if !regex {
		query = regexp.QuoteMeta(query)
	}
	if !sensitive {
		query = "(?i)" + query
	}
	pattern, err := regexp.Compile(query)
	if err != nil {
		return FileSearch{}, errors.New("invalid search regular expression")
	}
	return FileSearch{Pattern: pattern, include: pathGlobs(include), exclude: pathGlobs(exclude)}, nil
}

func (q FileSearch) Includes(path string) bool {
	return (q.include == nil || q.include.MatchString(path)) && (q.exclude == nil || !q.exclude.MatchString(path))
}

var globWildcards = strings.NewReplacer(
	`\*\*/`, "(.*/)?",
	`\*\*`, ".*",
	`\*`, "[^/]*",
	`\?`, "[^/]",
)

func pathGlobs(globs string) *regexp.Regexp {
	patterns := make([]string, 0)
	for item := range strings.SplitSeq(globs, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.Contains(item, "/") {
			item = "**/" + item
		}
		patterns = append(patterns, globWildcards.Replace(regexp.QuoteMeta(item)))
	}
	if len(patterns) == 0 {
		return nil
	}
	return regexp.MustCompile("(?s)^(" + strings.Join(patterns, "|") + ")$")
}
