package forge

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var pathSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ParseRemoteURL returns the host and the repository path of a git remote URL.
// The host keeps its port for http and https, except the default port. ssh and git URLs lose the port.
// It refuses local paths, file URLs, IPv6 hosts, query strings and bad paths.
func ParseRemoteURL(raw string) (host, path string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, " \t\r\n\\?#") || strings.ContainsFunc(raw, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", "", false
	}
	var rawHost, rawPath, rawPort string
	if scheme, _, found := strings.Cut(raw, "://"); found {
		switch strings.ToLower(scheme) {
		case "http", "https", "ssh", "git", "git+ssh", "git+https":
		default:
			return "", "", false
		}
		u, err := url.Parse(raw)
		if err != nil || strings.Contains(u.Host, "[") {
			return "", "", false
		}
		rawHost, rawPath = u.Hostname(), u.EscapedPath()
		if port := u.Port(); port != "" && isHTTPScheme(u.Scheme) {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				return "", "", false
			}
			if !(n == 443 && strings.EqualFold(u.Scheme, "https")) && !(n == 80 && strings.EqualFold(u.Scheme, "http")) {
				rawPort = port
			}
		}
	} else {
		left, rest, found := strings.Cut(raw, ":")
		if !found || strings.Contains(left, "/") {
			return "", "", false
		}
		rawHost = left
		if at := strings.LastIndex(left, "@"); at >= 0 {
			rawHost = left[at+1:]
		}
		rawPath = rest
		if len(rawHost) < 2 {
			return "", "", false
		}
	}
	if !validHost(rawHost) {
		return "", "", false
	}
	p := strings.TrimSuffix(strings.Trim(rawPath, "/"), ".git")
	segments := strings.Split(p, "/")
	if len(segments) < 2 {
		return "", "", false
	}
	for _, s := range segments {
		if s == "." || s == ".." || !pathSegment.MatchString(s) {
			return "", "", false
		}
	}
	host = strings.ToLower(rawHost)
	if rawPort != "" {
		host += ":" + rawPort
	}
	return host, p, true
}

func isHTTPScheme(scheme string) bool {
	s := strings.ToLower(scheme)
	return s == "http" || s == "https" || s == "git+https"
}

func validHost(h string) bool {
	if h == "" || h[0] == '.' || h[0] == '-' {
		return false
	}
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// Detect builds the repository of a remote for the given kind. The host comes from the URL, never from a rule about its name.
func Detect(remoteName, remoteURL string, kind Kind) (Repo, error) {
	host, path, ok := ParseRemoteURL(remoteURL)
	if !ok {
		return Repo{}, &NoForgeError{Remote: remoteName}
	}
	if strings.Contains(host, ":") {
		return Repo{}, fmt.Errorf("The remote host %s has a port. gh and glab cannot take a port in the host name. Use a remote URL without a port.", host)
	}
	if kind == GitHub && strings.Count(path, "/") != 1 {
		return Repo{}, &NotGitHubPathError{Path: path}
	}
	return Repo{Kind: kind, Host: host, Path: path, Remote: remoteName}, nil
}

// New returns the Forge for the kind of the repository. A nil runner means ExecRunner.
func New(repo Repo, r Runner) (Forge, error) {
	if r == nil {
		r = ExecRunner{}
	}
	switch repo.Kind {
	case GitHub:
		return newGitHub(repo, r)
	case GitLab:
		return newGitLab(repo, r)
	}
	return nil, fmt.Errorf("unknown forge kind %q", repo.Kind)
}
