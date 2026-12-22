package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

var errReviewGit = errors.New("unsupported comparison options. Upgrade Git on the session host for --no-lazy-fetch and --attr-source support")

func pinnedDiff(ctx context.Context, runner command.Local, prefix []string, versions vcs.Range, query vcs.DiffQuery) (vcs.Diff, error) {
	before, after := versions.Base.Version, versions.After
	if !objectID.MatchString(before) || !objectID.MatchString(after) || len(before) != len(after) {
		return vcs.Diff{}, errors.New("expected two full Git object IDs")
	}
	// Local edits to .gitattributes must not change a historical patch.
	prefix = append(prefix, "--no-lazy-fetch", "--attr-source="+after)
	if err := checkVersions(ctx, runner, prefix, before, after); err != nil {
		return vcs.Diff{}, err
	}
	files, _, err := trackedPreview(ctx, runner, prefix, []string{before, after}, query)
	if err != nil {
		return vcs.Diff{}, fmt.Errorf("cannot compare the selected versions. Check local history on the session host: %w", err)
	}
	if query.Path != "" {
		files = slices.DeleteFunc(files, func(file vcs.FileDiff) bool { return file.Path != query.Path })
	}
	if query.Contains == nil {
		return vcs.Diff{Files: files}, nil
	}
	files = slices.DeleteFunc(files, func(file vcs.FileDiff) bool { return file.Status == "deleted" })
	return searchBlobs(ctx, runner, prefix, after, files, query.Contains)
}

// Git also accepts two blobs or abbreviated IDs. Neither names a complete,
// unambiguous checkout in the repository's object format.
func checkVersions(ctx context.Context, runner command.Local, prefix []string, before, after string) error {
	input := []byte(before + "\n" + after + "\n")
	meta, err := runner.RunInput(ctx, input, "git", append(prefix, "cat-file", "--batch-check=%(objectname) %(objecttype)")...)
	if err != nil {
		// Git exits with usage status before cat-file runs on older versions.
		if code, ok := command.ExitCode(err); ok && code == 129 {
			return fmt.Errorf("%w: %w", errReviewGit, err)
		}
		return fmt.Errorf("inspect comparison versions: %w", err)
	}
	output := string(meta)
	for _, id := range []string{before, after} {
		line, rest, ok := strings.Cut(output, "\n")
		if !ok || (line != id+" commit" && line != id+" tree") {
			return fmt.Errorf("comparison version %s is not an available commit or tree. Fetch the missing revisions on the session host and refresh", id)
		}
		output = rest
	}
	return nil
}

// Read sizes and modes before requesting any bytes. NUL delimiters keep
// newlines inside filenames and the mode distinguishes links from text.
func searchBlobs(ctx context.Context, runner command.Local, prefix []string, after string, files []vcs.FileDiff, pattern *regexp.Regexp) (vcs.Diff, error) {
	n := min(len(files), previewFiles)
	result := vcs.Diff{Unsearched: len(files) - n}
	if n == 0 {
		return result, nil
	}
	var paths bytes.Buffer
	for _, file := range files[:n] {
		paths.WriteString(after + ":" + file.Path)
		paths.WriteByte(0)
	}
	check := append(slices.Clone(prefix), "cat-file", "-Z", "--batch-check=%(objectmode) %(objectname) %(objectsize)")
	meta, err := runner.RunInput(ctx, paths.Bytes(), "git", check...)
	if err != nil {
		return vcs.Diff{}, fmt.Errorf("inspect changed objects: %w", err)
	}
	rows := strings.Split(strings.TrimSuffix(string(meta), "\x00"), "\x00")
	if len(rows) != n {
		return vcs.Diff{}, errors.New("Git returned an incomplete object list")
	}
	var candidates []blob
	for i, row := range rows {
		fields := strings.Fields(row)
		if len(fields) == 2 && fields[1] == "submodule" {
			result.Unsearched++
			continue
		}
		if len(fields) != 3 || !objectID.MatchString(fields[1]) {
			return vcs.Diff{}, fmt.Errorf("cannot resolve the object for %q", files[i].Path)
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 {
			return vcs.Diff{}, errors.New("Git returned an invalid object size")
		}
		if (fields[0] != "100644" && fields[0] != "100755") || size > fileBytes {
			result.Unsearched++
			continue
		}
		candidates = append(candidates, blob{file: files[i], id: fields[1], size: size})
	}
	// Cap the in-memory working set even when every file is near the limit.
	for batch := range slices.Chunk(candidates, changeBytes/fileBytes) {
		if err := matchBlobs(ctx, runner, prefix, batch, pattern, &result); err != nil {
			return vcs.Diff{}, err
		}
	}
	return result, nil
}

type blob struct {
	file vcs.FileDiff
	id   string
	size int
}

func matchBlobs(ctx context.Context, runner command.Local, prefix []string, batch []blob, pattern *regexp.Regexp, result *vcs.Diff) error {
	var ids bytes.Buffer
	for _, b := range batch {
		ids.WriteString(b.id + "\n")
	}
	data, err := runner.RunInput(ctx, ids.Bytes(), "git", append(prefix, "cat-file", "--batch")...)
	if err != nil {
		return fmt.Errorf("read changed objects: %w", err)
	}
	for _, b := range batch {
		header, body, ok := bytes.Cut(data, []byte("\n"))
		if !ok || string(header) != b.id+" blob "+strconv.Itoa(b.size) || len(body) <= b.size || body[b.size] != '\n' {
			return fmt.Errorf("Git returned incomplete contents for %q", b.file.Path)
		}
		text, problem := previewText(body[:b.size], fileBytes)
		data = body[b.size+1:]
		if problem != "" {
			result.Unsearched++
		} else if pattern.Match(text) {
			result.Files = append(result.Files, b.file)
		}
	}
	return nil
}
