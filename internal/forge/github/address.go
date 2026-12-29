package github

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/vcs"
)

// repository is one on GitHub, as a remote's address names it.
type repository struct {
	// host is the server or the ssh alias for it, in lower case, and path its
	// owner and name.
	host, path string
	// prefix is the address before path, kept for a fork's.
	prefix string
}

func (r repository) name() string { return path.Base(r.path) }

// server is the GitHub that has it, whichever address leads there.
func (r repository) server() string {
	if servesPages(r.host) {
		return r.host
	}
	return "github.com"
}

// onServer names it to gh, which would otherwise ask the server GH_HOST sets.
func (r repository) onServer() string { return r.server() + "/" + r.path }

// hosted reports whether GitHub has it: on github.com, under an ssh alias such
// as github.com-work, or on the server gh is set to with GH_HOST.
func (r repository) hosted() bool {
	return r.host == "ssh.github.com" || strings.HasPrefix(r.host, "github.com-") || servesPages(r.host)
}

// servesPages reports whether host is where a browser finds GitHub.
func servesPages(host string) bool {
	return host == "github.com" || host != "" && host == strings.ToLower(os.Getenv("GH_HOST"))
}

// sibling is the address of another repository on the same server.
func (r repository) sibling(path string) string { return r.prefix + path + ".git" }

// repositoryOf reads an https, ssh or scp address; the zero repository is one
// with no owner and name.
func repositoryOf(remote string) repository {
	remote = strings.TrimSpace(remote)
	server, rest, scp := strings.Cut(remote, ":")
	var found repository
	if strings.Contains(remote, "://") {
		parsed, err := url.Parse(remote)
		if err != nil {
			return repository{}
		}
		found.host, rest = parsed.Hostname(), parsed.Path
		found.prefix = strings.TrimSuffix(remote, strings.TrimPrefix(parsed.EscapedPath(), "/"))
	} else {
		_, host, user := strings.Cut(server, "@")
		if !scp || !user {
			return repository{}
		}
		found.host, found.prefix = host, server+":"
	}
	found.host = strings.ToLower(found.host)
	found.path = strings.TrimSuffix(strings.Trim(rest, "/"), ".git")
	if owner, name, ok := strings.Cut(found.path, "/"); !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return repository{}
	}
	return found
}

// pullRef is where GitHub publishes a pull request's head in the repository
// it joins, even after its branch is deleted.
func pullRef(number int) string { return fmt.Sprintf("refs/pull/%d/head", number) }

// tracked is the pull request or branch a line follows.
type tracked struct {
	repository repository
	// number is set when the line tracks a pull request's own ref.
	number int
	// branch is the one to search by, in fork, an owner, when it is another's;
	// otherwise it is one of repository's own.
	branch, fork string
	onDefault    bool
}

// errElsewhere is a line that follows one on another server, whose names are
// not this server's to hear of.
var errElsewhere = errors.New("the checkout and its upstream must be on the same GitHub server")

// trackedOf reads what line follows. It reports false for a checkout with no
// line or no repository.
func trackedOf(line vcs.State) (tracked, bool, error) {
	origin := repositoryOf(line.RemoteURL)
	if origin.path == "" || line.Line == "" {
		return tracked{}, false, nil
	}
	found := tracked{repository: origin, branch: line.Line, onDefault: line.Line == line.DefaultLine}
	upstream := origin
	if line.UpstreamRemote != "" {
		upstream = repositoryOf(line.UpstreamRemote)
		if !upstream.hosted() || upstream.server() != origin.server() {
			return tracked{}, false, errElsewhere
		}
	}
	if text, ok := strings.CutPrefix(line.UpstreamRef, "refs/pull/"); ok {
		number, isHead := strings.CutSuffix(text, "/head")
		id, err := strconv.Atoi(number)
		if !isHead || err != nil || id <= 0 {
			return tracked{}, false, errors.New("the branch tracks an invalid pull request ref")
		}
		found.number, found.repository = id, upstream
		return found, true, nil
	}
	if line.UpstreamLine != "" {
		found.branch = line.UpstreamLine
		if upstream.path != origin.path {
			found.fork, _, _ = strings.Cut(upstream.path, "/")
		}
	}
	return found, true, nil
}

// Parse reads a pull request's number or its address in the repository at remote.
func (f *Forge) Parse(text, remote string) (string, error) {
	text = strings.TrimSpace(text)
	if number, err := strconv.Atoi(strings.TrimPrefix(text, "#")); err == nil && number > 0 {
		return strconv.Itoa(number), nil
	}
	link, err := url.Parse(text)
	if err != nil || link.Scheme != "https" || link.User != nil || !servesPages(strings.ToLower(link.Hostname())) {
		return "", errors.New("give a pull request number or its GitHub address")
	}
	parts := strings.Split(strings.Trim(link.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "pull" {
		return "", errors.New("give a GitHub pull request's address")
	}
	if !strings.EqualFold(repositoryOf(remote).path, parts[0]+"/"+parts[1]) {
		return "", errors.New("that pull request belongs to another repository")
	}
	number, err := strconv.Atoi(parts[3])
	if err != nil || number <= 0 {
		return "", errors.New("the pull request's address has no valid number")
	}
	return strconv.Itoa(number), nil
}
