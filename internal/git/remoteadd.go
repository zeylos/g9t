package git

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// RemoteNameTakenError says that a remote with the name already exists.
type RemoteNameTakenError struct{ Name string }

func (e *RemoteNameTakenError) Error() string {
	return "The remote " + e.Name + " already exists."
}

// ErrEmptyRemoteURL says that the URL is empty after a trim of the blanks.
var ErrEmptyRemoteURL = errors.New("The URL is empty.")

// RemoteNameOverlapError says that the name nests with an existing remote, as a path prefix in either direction.
type RemoteNameOverlapError struct{ Name, Other string }

func (e *RemoteNameOverlapError) Error() string {
	return "The remote name " + strconv.Quote(e.Name) + " overlaps the remote " + e.Other + "."
}

// ErrControlInRemoteURL says that the URL holds a control character.
var ErrControlInRemoteURL = errors.New("The URL has a control character.")

// CheckNewRemoteName checks name against the names of the existing remotes. It starts no process.
func CheckNewRemoteName(name string, existing []string) error {
	if !ValidNewRemoteName(name) {
		return &NewRemoteNameError{Name: name}
	}
	for _, other := range existing {
		if strings.EqualFold(name, other) {
			return &RemoteNameTakenError{Name: name}
		}
	}
	lower := strings.ToLower(name)
	for _, other := range existing {
		o := strings.ToLower(other)
		if strings.HasPrefix(lower, o+"/") || strings.HasPrefix(o, lower+"/") {
			return &RemoteNameOverlapError{Name: name, Other: other}
		}
	}
	return nil
}

// NewRemoteNameError says that the name is not valid for a new remote.
type NewRemoteNameError struct{ Name string }

func (e *NewRemoteNameError) Error() string {
	return "The remote name " + strconv.Quote(e.Name) + " is not valid."
}

// ValidNewRemoteName reports whether git accepts name for git remote add.
// It checks the name like git: refs/remotes/<name>/test must be a valid ref name.
func ValidNewRemoteName(name string) bool {
	return ValidRemoteName(name) && validRefFormat("refs/remotes/"+name+"/test")
}

// validRefFormat ports check_refname_format of git with no flag.
func validRefFormat(ref string) bool {
	if ref == "@" || strings.HasSuffix(ref, ".") {
		return false
	}
	for _, c := range strings.Split(ref, "/") {
		if !validRefComponent(c) {
			return false
		}
	}
	return true
}

func validRefComponent(c string) bool {
	if c == "" || c[0] == '.' || strings.HasSuffix(c, ".lock") {
		return false
	}
	if strings.Contains(c, "..") || strings.Contains(c, "@{") {
		return false
	}
	for i := 0; i < len(c); i++ {
		if c[i] <= ' ' || c[i] == 0x7f || strings.IndexByte("~^:?*[\\", c[i]) >= 0 {
			return false
		}
	}
	return true
}

const maxOwnerLen = 64

var ownerPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ProposeRemoteName returns the name that the Name prompt shows first, or "".
// It is origin for the first remote. Else it is the owner part of the URL.
func ProposeRemoteName(url string, existing []string) string {
	if len(existing) == 0 {
		return "origin"
	}
	owner := urlOwner(strings.TrimSpace(url))
	if len(owner) > maxOwnerLen || !ownerPattern.MatchString(owner) || allDigits(owner) || CheckNewRemoteName(owner, existing) != nil {
		return ""
	}
	return owner
}

func allDigits(s string) bool {
	return strings.Trim(s, "0123456789") == ""
}

// urlOwner returns the second last path segment of the URL, or "" if the URL is not plain.
func urlOwner(url string) string {
	if i := strings.Index(url, "::"); i >= 0 && !strings.Contains(url[:i], "/") || strings.IndexFunc(url, unicode.IsSpace) >= 0 {
		return ""
	}
	if strings.IndexFunc(url, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return ""
	}
	if strings.HasPrefix(url, "//") {
		return ""
	}
	path := url
	if scheme, rest, ok := strings.Cut(url, "://"); ok && !strings.Contains(scheme, "/") {
		rest, _, _ = strings.Cut(rest, "#")
		rest, _, _ = strings.Cut(rest, "?")
		_, path, _ = strings.Cut(rest, "/")
		if strings.ContainsAny(path, ";%@") {
			return ""
		}
	} else if i := strings.IndexByte(url, ':'); i >= 0 && !strings.Contains(url[:i], "/") {
		if strings.HasPrefix(url[i:], "::") || strings.Contains(url[:i], "::") {
			return ""
		}
		path = url[i+1:]
		if strings.ContainsAny(path, ";%@") || allDigits(strings.SplitN(strings.TrimLeft(path, "/"), "/", 2)[0]) {
			return ""
		}
	}
	var parts []string
	for _, p := range strings.Split(path, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) < 2 {
		return ""
	}
	if last := strings.TrimSuffix(parts[len(parts)-1], ".git"); last == "" {
		return ""
	}
	return parts[len(parts)-2]
}

// RemoteAdd checks the values, then runs git remote add. It does not fetch.
func (r *Repo) RemoteAdd(ctx context.Context, name, url string) (string, error) {
	if strings.TrimSpace(url) == "" {
		return "", ErrEmptyRemoteURL
	}
	if strings.IndexFunc(url, unicode.IsControl) >= 0 {
		return "", ErrControlInRemoteURL
	}
	names, err := r.configuredRemoteNames(ctx)
	if err != nil {
		return "", err
	}
	if err := CheckNewRemoteName(name, names); err != nil {
		return "", err
	}
	out, err := r.runWrite(context.WithValue(ctx, noTraceKey{}, true), "", nil, "remote", "add", "--end-of-options", name, url)
	out = HideURL(out, url)
	var ge *Error
	if errors.As(err, &ge) {
		ge.Stderr = HideURL(ge.Stderr, url)
		for i, a := range ge.Args {
			ge.Args[i] = HideURL(a, url)
		}
	}
	return out, err
}

// HideURL removes the password of url from text. It replaces the URL with DisplayURL(url) and each user:password@ with user@.
// The second step covers a text that git cut in the middle of the URL.
// A JSON trace shows the URL with escapes, so each step also replaces the JSON forms of its search text.
func HideURL(text, url string) string {
	if url == "" {
		return text
	}
	text = replaceAllForms(text, url, DisplayURL(url))
	scheme, rest, ok := strings.Cut(url, "://")
	if !ok || scheme == "" || strings.Contains(scheme, "/") {
		return text
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[:i]
	}
	at := strings.LastIndexByte(rest, '@')
	if at < 0 {
		return text
	}
	user, _, hasPassword := strings.Cut(rest[:at], ":")
	if !hasPassword {
		return text
	}
	return replaceAllForms(text, rest[:at+1], user+"@")
}

func replaceAllForms(text, old, replacement string) string {
	text = strings.ReplaceAll(text, old, replacement)
	for _, form := range jsonForms(old) {
		text = strings.ReplaceAll(text, form, jsonForms(replacement)[0])
	}
	return text
}

// jsonForms returns the escaped forms of s as a JSON string, with no quotes: the first has no HTML escape, the second has it.
func jsonForms(s string) []string {
	var forms []string
	for _, html := range []bool{false, true} {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(html)
		if enc.Encode(s) != nil {
			continue
		}
		form := strings.TrimSuffix(b.String(), "\n")
		forms = append(forms, form[1:len(form)-1])
	}
	return forms
}

// configuredRemoteNames lists the remotes of all scopes and the legacy remotes/ and branches/ files. git refuses a new name that clashes with one.
// git lowercases the subsection of a legacy [remote.Name] section; the case-insensitive checks cover it.
func (r *Repo) configuredRemoteNames(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, "config", "-z", "--name-only", "--list")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, key := range strings.Split(string(out), "\x00") {
		if len(key) < 7 || !strings.EqualFold(key[:7], "remote.") {
			continue
		}
		if i := strings.LastIndexByte(key, '.'); i > 7 {
			names = append(names, key[7:i])
		}
	}
	for _, legacy := range []string{"remotes", "branches"} {
		if entries, err := os.ReadDir(filepath.Join(r.commonDir, legacy)); err == nil {
			for _, e := range entries {
				names = append(names, e.Name())
			}
		}
	}
	return names, nil
}
