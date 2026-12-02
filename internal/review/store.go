package review

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// NewID returns a random text of 8 hex characters.
func NewID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// LocalPath returns the draft file of a worktree.
func LocalPath(gitDir string) string {
	return filepath.Join(gitDir, "g9t", "review.json")
}

// PullRequestPath returns the draft file of a pull request.
func PullRequestPath(commonDir, remote string, number int) string {
	return filepath.Join(commonDir, "g9t", fmt.Sprintf("pr-%s-%d.json", encodeRemote(remote), number))
}

const maxRemoteName = 80

// encodeRemote writes each byte outside [A-Za-z0-9._-] as %XX, so two remote names never give one file name.
// A name that is longer than maxRemoteName after the encoding becomes a prefix, "~" and a hash.
func encodeRemote(remote string) string {
	var b strings.Builder
	for i := 0; i < len(remote); i++ {
		c := remote[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == '_':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	if b.Len() <= maxRemoteName {
		return b.String()
	}
	sum := sha256.Sum256([]byte(remote))
	return b.String()[:48] + "~" + hex.EncodeToString(sum[:8])
}

// StoreFor returns the store of a target: the worktree file in gitDir, or the pull request file in commonDir.
func StoreFor(gitDir, commonDir string, t Target) *Store {
	if t.Kind != TargetPullRequest {
		return Open(LocalPath(gitDir))
	}
	return &Store{path: PullRequestPath(commonDir, t.Remote, t.Number), target: t}
}

// Store reads and writes one draft file.
type Store struct {
	path   string
	target Target
}

// Open returns a store for the draft file at path.
func Open(path string) *Store { return &Store{path: path, target: Target{Kind: TargetWorktree}} }

// Path returns the path of the draft file.
func (s *Store) Path() string { return s.path }

// Target returns the target of the store.
func (s *Store) Target() Target { return s.target }

func (s *Store) emptyReview() Review {
	return Review{Version: Version, Target: s.target, Comments: []Comment{}}
}

// Load reads the draft file. A missing file gives an empty review.
func (s *Store) Load() (Review, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s.emptyReview(), nil
	}
	if err != nil {
		return Review{}, err
	}
	if len(data) == 0 {
		return Review{}, fmt.Errorf("read %s: file is empty", s.path)
	}
	var r Review
	if err := json.Unmarshal(data, &r); err != nil {
		return Review{}, fmt.Errorf("read %s: %w", s.path, err)
	}
	if r.Version != Version {
		return Review{}, fmt.Errorf("read %s: unsupported version %d", s.path, r.Version)
	}
	if r.Comments == nil {
		r.Comments = []Comment{}
	}
	if err := s.checkTarget(r.Target); err != nil {
		return Review{}, err
	}
	return r, nil
}

// TargetMismatchError says that a draft file belongs to another repository.
type TargetMismatchError struct {
	Path         string
	Stored, Want Target
}

func (e *TargetMismatchError) Error() string {
	if strings.EqualFold(e.Stored.Host, e.Want.Host) && e.Stored.Repo == e.Want.Repo {
		return fmt.Sprintf("The draft file %s is a %s review. Move or delete it to start a %s review of %s/%s.",
			e.Path, forgeName(e.Stored.Forge), forgeName(e.Want.Forge), e.Want.Host, e.Want.Repo)
	}
	return fmt.Sprintf("The draft file %s belongs to %s/%s. Move or delete it to start a review of %s/%s.",
		e.Path, e.Stored.Host, e.Stored.Repo, e.Want.Host, e.Want.Repo)
}

func forgeName(f string) string {
	if f == ForgeGitLab {
		return "GitLab merge request"
	}
	return "GitHub pull request"
}

// checkTarget compares the host in lower case, the repository path exactly and the forge when both files name one.
// Two remote names that differ only in case share one file on a case-insensitive file system. The check catches it only when the repositories differ.
func (s *Store) checkTarget(stored Target) error {
	if s.target.Kind != TargetPullRequest || (stored.Host == "" && stored.Repo == "") {
		return nil
	}
	sameForge := stored.Forge == "" || s.target.Forge == "" || stored.Forge == s.target.Forge
	if sameForge && strings.EqualFold(stored.Host, s.target.Host) && stored.Repo == s.target.Repo {
		return nil
	}
	return &TargetMismatchError{Path: s.path, Stored: stored, Want: s.target}
}

// Update applies fn to the fresh content of the draft file and writes the result.
func (s *Store) Update(fn func(*Review) error) (Review, error) {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Review{}, err
	}
	// MkdirAll keeps the mode of an existing directory.
	_ = os.Chmod(dir, 0o700)
	unlock, err := s.lock()
	if err != nil {
		return Review{}, err
	}
	defer unlock()
	s.removeOldTemps()
	r, err := s.Load()
	if err != nil {
		return Review{}, err
	}
	if s.target.Kind == TargetPullRequest {
		r.Target = s.target
	}
	if err := fn(&r); err != nil {
		return Review{}, err
	}
	if err := s.write(&r); err != nil {
		return Review{}, err
	}
	return r, nil
}

// ModTime returns the change time of the draft file.
func (s *Store) ModTime() (time.Time, bool) {
	fi, err := os.Stat(s.path)
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

func (s *Store) write(r *Review) error {
	out := *r
	out.Version = Version
	out.Comments = make([]Comment, len(r.Comments))
	for i, c := range r.Comments {
		c.CreatedAt = c.CreatedAt.UTC().Truncate(time.Second)
		c.UpdatedAt = c.UpdatedAt.UTC().Truncate(time.Second)
		if c.LineText == nil {
			c.LineText = []string{}
		}
		out.Comments[i] = c
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".review-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	// The new file is in place. A failure here must not make the caller retry the update.
	if d, err := os.Open(filepath.Dir(s.path)); err == nil {
		syncDir(d)
		d.Close()
	}
	return nil
}

var syncDir = func(d *os.File) error { return d.Sync() }
