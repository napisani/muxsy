package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

const (
	changeBytes   = 1 << 20
	metadataBytes = 256 << 10
	previewFiles  = 300
	fileBytes     = 128 << 10
)

// WorktreeChanges reads this host's checkout against HEAD. Only changed regular
// text files are opened for content search; their contents never leave the host.
func WorktreeChanges(ctx context.Context, dir string, query vcs.DiffQuery) (vcs.WorktreeDiff, error) {
	if query.Path != "" && (!filepath.IsLocal(query.Path) || filepath.Clean(query.Path) != query.Path || query.Path == ".") {
		return vcs.WorktreeDiff{}, errors.New("expected an exact checkout-relative changed path")
	}
	var runner command.Local
	top, err := runner.RunBounded(ctx, fileBytes, "git", "-C", dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return vcs.WorktreeDiff{}, fmt.Errorf("find the pane's Git checkout: %w", err)
	}
	path := strings.TrimSuffix(string(top), "\n")
	root, err := os.OpenRoot(path)
	if err != nil {
		return vcs.WorktreeDiff{}, err
	}
	defer root.Close()
	prefix, err := diffOptions(ctx, runner, path)
	if err != nil {
		return vcs.WorktreeDiff{}, err
	}
	files, remaining, err := listChanges(ctx, runner, prefix, query.Path)
	if err != nil {
		return vcs.WorktreeDiff{}, err
	}
	view := vcs.WorktreeDiff{Root: path, Files: make([]vcs.FileDiff, 0, len(files))}
	reads := 0
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return vcs.WorktreeDiff{}, err
		}
		if query.Path != "" && file.Path != query.Path {
			continue
		}
		if query.Contains != nil && file.Status == "deleted" {
			continue
		}
		if file.Status != "untracked" && query.Contains == nil {
			view.Files = append(view.Files, file)
			continue
		}
		if reads >= previewFiles || (remaining <= 0 && query.Contains == nil) {
			if query.Contains != nil {
				view.Unsearched++
				continue
			}
			file.Deferred = true
		} else {
			reads++
			text, problem := readChangedText(root, file.Path)
			if query.Contains != nil {
				if problem != "" {
					view.Unsearched++
				}
				if problem != "" || !query.Contains.Match(text) {
					continue
				}
			}
			if file.Status == "untracked" {
				file.Patch, file.Problem = addedPatch(text), problem
				if len(file.Patch) > remaining {
					file.Patch, file.Deferred = "", true
				}
				remaining -= len(file.Patch)
			}
		}
		view.Files = append(view.Files, file)
	}
	return view, nil
}

func listChanges(ctx context.Context, runner command.Local, prefix []string, path string) ([]vcs.FileDiff, int, error) {
	paths := []string{"--"}
	if path != "" {
		paths = append(paths, path)
	}
	diff := append(slices.Clone(prefix), "diff", "--no-color", "--no-renames", "--no-ext-diff", "--no-textconv", "--no-relative", "--ignore-submodules=dirty", "--submodule=short", "-z")
	patchArgs := append(slices.Clone(diff), "--raw", "--patch", "--unified=12", "--line-prefix=", "--output-indicator-new=+", "--output-indicator-old=-", "--output-indicator-context= ", "HEAD")
	patches, err := runner.RunBounded(ctx, changeBytes, "git", append(patchArgs, paths...)...)
	var files []vcs.FileDiff
	if errors.Is(err, command.ErrOutputLimit) {
		files, err = changedNames(ctx, runner, append(append(diff, "--name-status", "HEAD"), paths...), path != "")
	} else if err == nil {
		files, err = trackedChanges(string(patches))
	}
	if err != nil {
		return nil, 0, fmt.Errorf("compare the checkout with HEAD: %w", err)
	}
	untrackedArgs := append(slices.Clone(prefix), "ls-files", "-z", "--others", "--exclude-standard")
	untracked, err := runner.RunBounded(ctx, metadataBytes, "git", append(untrackedArgs, paths...)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list untracked files: %w", err)
	}
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		seen[file.Path] = true
	}
	for name := range strings.SplitSeq(string(untracked), "\x00") {
		if name != "" && !seen[name] {
			files = append(files, vcs.FileDiff{Path: name, Status: "untracked"})
		}
	}
	return files, changeBytes - len(patches), nil
}

func changedNames(ctx context.Context, runner command.Local, args []string, selected bool) ([]vcs.FileDiff, error) {
	output, err := runner.RunBounded(ctx, metadataBytes, "git", args...)
	if err != nil || len(output) == 0 {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return nil, errors.New("Git returned an invalid file list")
	}
	files := make([]vcs.FileDiff, 0, len(fields)/2)
	for pair := range len(fields) / 2 {
		file := vcs.FileDiff{Path: fields[pair*2+1], Status: changeStatus(fields[pair*2]), Deferred: !selected}
		if selected {
			file.Problem = "This file exceeds the diff preview limit."
		}
		files = append(files, file)
	}
	return files, nil
}

func diffOptions(ctx context.Context, runner command.Local, dir string) ([]string, error) {
	prefix := []string{"--no-optional-locks", "--literal-pathspecs", "-C", dir, "-c", "core.fsmonitor=false"}
	// Git may run a configured clean filter while comparing worktree bytes.
	keys, err := runner.RunBounded(ctx, fileBytes, "git", append(prefix, "config", "--null", "--name-only", "--get-regexp", `^filter\..*\.(clean|process|required)$`)...)
	if code, ok := command.ExitCode(err); err != nil && !(ok && code == 1) {
		return nil, err
	}
	for key := range strings.SplitSeq(string(keys), "\x00") {
		if key == "" {
			continue
		}
		value := ""
		if strings.HasSuffix(key, ".required") {
			value = "false"
		}
		prefix = append(prefix, "-c", key+"="+value)
	}
	return prefix, nil
}

func trackedChanges(output string) ([]vcs.FileDiff, error) {
	if output == "" {
		return nil, nil
	}
	// --raw -z supplies exact paths, in the same order as the patch sections.
	meta, patch, ok := strings.Cut(output, "\x00\x00")
	if !ok {
		return nil, errors.New("Git did not separate file metadata from patches")
	}
	records := strings.Split(meta, "\x00")
	patches := strings.Split(strings.TrimPrefix(patch, "diff --git "), "\ndiff --git ")
	if len(records)%2 != 0 {
		return nil, errors.New("Git returned an invalid file record")
	}
	files := make([]vcs.FileDiff, 0, len(records)/2)
	for pair := range len(records) / 2 {
		header := strings.Fields(records[pair*2])
		if len(header) != 5 || len(patches) == 0 {
			return nil, errors.New("Git returned an invalid file record")
		}
		_, body, _ := strings.Cut(patches[0], "\n")
		patches = patches[1:]
		if header[4] == "T" {
			// Git writes a deletion and then an addition for a type change.
			if len(patches) == 0 {
				return nil, errors.New("Git did not include the new file type")
			}
			_, added, _ := strings.Cut(patches[0], "\n")
			body += "\n" + added
			patches = patches[1:]
		}
		files = append(files, vcs.FileDiff{Path: records[pair*2+1], Status: changeStatus(header[4]), Patch: body})
	}
	if len(patches) != 0 {
		return nil, errors.New("Git returned extra patch sections")
	}
	return files, nil
}

func changeStatus(status string) string {
	switch status {
	case "A":
		return "added"
	case "D":
		return "deleted"
	default:
		return "modified"
	}
}

func readChangedText(root *os.Root, name string) ([]byte, string) {
	entry, err := root.Lstat(name)
	if err != nil || !entry.Mode().IsRegular() {
		return nil, "File is unavailable or is not a regular file."
	}
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, "File is unavailable or is a symbolic link."
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, "Not a regular file."
	}
	text, err := io.ReadAll(io.LimitReader(file, fileBytes+1))
	if err != nil {
		return nil, "Could not read this file."
	}
	if len(text) > fileBytes {
		return nil, "File exceeds the text preview limit."
	}
	if !utf8.Valid(text) || bytes.ContainsRune(text, '\x00') {
		return nil, "Binary file."
	}
	return text, ""
}

func addedPatch(text []byte) string {
	if len(text) == 0 {
		return ""
	}
	body := string(text)
	rows := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	patch := "@@ -0,0 +1," + strconv.Itoa(len(rows)) + " @@\n+" + strings.Join(rows, "\n+") + "\n"
	if !strings.HasSuffix(body, "\n") {
		patch += "\\ No newline at end of file\n"
	}
	return patch
}
