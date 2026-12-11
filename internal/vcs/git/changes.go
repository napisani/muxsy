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
	contextRows   = 12_000
	fileBytes     = 128 << 10
)

// WorktreeRoot finds the checkout that owns dir, not its main repository.
func WorktreeRoot(ctx context.Context, dir string) (string, error) {
	var runner command.Local
	top, err := runner.RunBounded(ctx, fileBytes, "git", "-C", dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("find the pane's Git checkout: %w", err)
	}
	return strings.TrimSuffix(string(top), "\n"), nil
}

// WorktreeChanges reads this host's checkout against HEAD. Content search
// returns matches by path; full context is confined to one changed path.
func WorktreeChanges(ctx context.Context, dir string, query vcs.DiffQuery) (vcs.WorktreeDiff, error) {
	if query.Path != "" && (!filepath.IsLocal(query.Path) || filepath.Clean(query.Path) != query.Path || query.Path == ".") {
		return vcs.WorktreeDiff{}, errors.New("expected an exact checkout-relative changed path")
	}
	if query.FullContext && (query.Path == "" || query.Contains != nil) {
		return vcs.WorktreeDiff{}, errors.New("full context requires one exact changed path")
	}
	path, err := WorktreeRoot(ctx, dir)
	if err != nil {
		return vcs.WorktreeDiff{}, err
	}
	var runner command.Local
	root, err := os.OpenRoot(path)
	if err != nil {
		return vcs.WorktreeDiff{}, err
	}
	defer root.Close()
	prefix, err := diffOptions(ctx, runner, path)
	if err != nil {
		return vcs.WorktreeDiff{}, err
	}
	files, remaining, err := listChanges(ctx, runner, prefix, query)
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
				if query.FullContext && strings.Count(file.Patch, "\n") > contextRows {
					file.Patch = ""
					file.Problem = "Full context exceeds the diff preview limit."
				}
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

func listChanges(ctx context.Context, runner command.Local, prefix []string, query vcs.DiffQuery) ([]vcs.FileDiff, int, error) {
	paths := []string{"--"}
	if query.Path != "" {
		paths = append(paths, query.Path)
	}
	files, remaining, err := trackedPreview(ctx, runner, prefix, query)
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
	return files, remaining, nil
}

func trackedPreview(ctx context.Context, runner command.Local, prefix []string, query vcs.DiffQuery) ([]vcs.FileDiff, int, error) {
	diff := append(slices.Clone(prefix), "diff", "--no-color", "--find-renames", "-l200", "--no-ext-diff", "--no-textconv", "--no-relative", "--ignore-submodules=dirty", "--submodule=short", "-z")
	names := append(slices.Clone(diff), "--name-status", "HEAD", "--")
	paths := []string{"--"}
	var selected vcs.FileDiff
	if query.Path != "" {
		// Restricting Git to the destination alone loses the rename's source.
		files, err := changedNames(ctx, runner, names)
		if err != nil {
			return nil, 0, err
		}
		index := slices.IndexFunc(files, func(file vcs.FileDiff) bool { return file.Path == query.Path })
		if index < 0 {
			return nil, changeBytes, nil
		}
		selected = files[index]
		paths = append(paths, selected.Path)
		if selected.PreviousPath != "" {
			paths = append(paths, selected.PreviousPath)
		}
	}
	contextLines := "--unified=12"
	if query.FullContext {
		// Every line that could fit within the byte limit fits this context.
		contextLines = "--unified=" + strconv.Itoa(changeBytes)
	}
	patchArgs := append(slices.Clone(diff), "--raw", "--patch", "--no-abbrev", "--full-index", contextLines, "--line-prefix=", "--output-indicator-new=+", "--output-indicator-old=-", "--output-indicator-context= ", "HEAD")
	patches, err := runner.RunBounded(ctx, changeBytes, "git", append(patchArgs, paths...)...)
	if errors.Is(err, command.ErrOutputLimit) {
		if query.Path != "" {
			selected.Problem = "This file exceeds the diff preview limit."
			return []vcs.FileDiff{selected}, 0, nil
		}
		files, namesErr := changedNames(ctx, runner, names)
		for index := range files {
			files[index].Deferred = true
		}
		return files, changeBytes, namesErr
	}
	if err != nil {
		return nil, 0, err
	}
	files, err := trackedChanges(string(patches))
	if err == nil && query.FullContext {
		for i := range files {
			if files[i].Path == selected.Path && files[i].PreviousPath == selected.PreviousPath {
				files[i] = completeContext(ctx, runner, prefix, string(patches), files[i])
			}
		}
	}
	return files, changeBytes - len(patches), err
}

func completeContext(ctx context.Context, runner command.Local, prefix []string, output string, file vcs.FileDiff) vcs.FileDiff {
	if !strings.Contains(file.Patch, "\n@@ ") && !strings.HasPrefix(file.Patch, "@@ ") && !strings.Contains(file.Patch, "\nBinary files ") {
		// Mode-only and exact renames have no hunk. The raw record names the
		// immutable blob that Git compared, even if HEAD moves before this read.
		meta, _, _ := strings.Cut(output, "\x00")
		fields := strings.Fields(meta)
		if len(fields) == 5 && (fields[0] == ":100644" || fields[0] == ":100755") &&
			(fields[1] == "100644" || fields[1] == "100755") && fields[4] != "U" {
			text, err := runner.RunBounded(ctx, changeBytes-len(output), "git", append(slices.Clone(prefix), "cat-file", "blob", fields[2])...)
			switch {
			case errors.Is(err, command.ErrOutputLimit):
				file.Problem = "Full context exceeds the diff preview limit."
			case err != nil:
				file.Problem = "Could not read the original text."
			case !utf8.Valid(text) || bytes.ContainsRune(text, '\x00'):
				file.Problem = "Binary file."
			case len(text) != 0:
				body := strings.TrimSuffix(string(text), "\n")
				count := strings.Count(body, "\n") + 1
				file.Patch += fmt.Sprintf("@@ -1,%d +1,%d @@\n %s\n", count, count, strings.ReplaceAll(body, "\n", "\n "))
			}
		}
	}
	if len(file.Patch) > changeBytes || strings.Count(file.Patch, "\n") > contextRows {
		file.Patch = ""
		file.Problem = "Full context exceeds the diff preview limit."
	}
	return file
}

func changedNames(ctx context.Context, runner command.Local, args []string) ([]vcs.FileDiff, error) {
	output, err := runner.RunBounded(ctx, metadataBytes, "git", args...)
	if err != nil || len(output) == 0 {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	var files []vcs.FileDiff
	for len(fields) != 0 {
		file, rest, err := changedPath(fields[0], fields[1:])
		if err != nil {
			return nil, err
		}
		files, fields = append(files, file), rest
	}
	return files, nil
}

func changedPath(status string, fields []string) (vcs.FileDiff, []string, error) {
	if len(fields) == 0 || fields[0] == "" || status == "" {
		return vcs.FileDiff{}, nil, errors.New("Git returned an invalid file record")
	}
	file := vcs.FileDiff{Path: fields[0], Status: changeStatus(status)}
	if status[0] == 'R' {
		if len(fields) < 2 || fields[1] == "" {
			return vcs.FileDiff{}, nil, errors.New("Git returned an incomplete rename")
		}
		file.PreviousPath, file.Path = file.Path, fields[1]
		return file, fields[2:], nil
	}
	return file, fields[1:], nil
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
	patch, ok = strings.CutPrefix(patch, "diff --git ")
	if !ok {
		return nil, errors.New("Git did not include a patch section")
	}
	patches := strings.Split(patch, "\ndiff --git ")
	var files []vcs.FileDiff
	for len(records) != 0 {
		header := strings.Fields(records[0])
		if len(header) != 5 || len(patches) == 0 {
			return nil, errors.New("Git returned an invalid file record")
		}
		file, rest, err := changedPath(header[4], records[1:])
		if err != nil {
			return nil, err
		}
		records = rest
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
		file.Patch = body
		files = append(files, file)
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
