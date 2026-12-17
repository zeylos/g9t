package git

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// ErrEmptyTagName says that the tag name is empty after a trim of the blanks.
var ErrEmptyTagName = errors.New("The tag name is empty.")

// ErrNoHeadCommit says that HEAD has no commit to tag.
var ErrNoHeadCommit = errors.New("HEAD has no commit.")

// ErrHeadChanged says that HEAD is no more on the commit that the request named.
var ErrHeadChanged = errors.New("HEAD changed. Try again.")

// ErrTagSignNeedsMessage says that tag.gpgSign is set and the request has no message. git would start an editor, or it would make a lightweight tag that it does not sign.
var ErrTagSignNeedsMessage = errors.New("tag.gpgSign is set: a signed tag needs a message.")

// TagSignError says that git could not sign the tag, for example because the key needs a passphrase that no agent holds. No tag exists then.
type TagSignError struct{}

func (e *TagSignError) Error() string {
	return "The tag signature failed. Unlock the key in gpg-agent or ssh-agent, then try again."
}

// TagNameError says that the name is not valid for a new tag.
type TagNameError struct{ Name string }

func (e *TagNameError) Error() string {
	return "The tag name " + strconv.Quote(e.Name) + " is not valid."
}

// TagExistsError says that a tag with the name already exists.
type TagExistsError struct{ Name string }

func (e *TagExistsError) Error() string {
	return "The tag " + e.Name + " already exists."
}

// CheckNewTagName checks name like git: it must not start with "-", and refs/tags/<name> must be a valid ref name. It starts no process.
func CheckNewTagName(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyTagName
	}
	if strings.HasPrefix(name, "-") || name == "HEAD" || !validRefFormat("refs/tags/"+name) {
		return &TagNameError{Name: name}
	}
	return nil
}

// TagCreate adds the tag name on hash, which must be the commit of HEAD. A message that is blank gives a lightweight tag.
// Else the tag is annotated. git signs as tag.gpgSign and tag.forceSignAnnotated say, and a signed tag needs a message. It never starts an editor, it never waits for a passphrase and it never moves a tag.
func (r *Repo) TagCreate(ctx context.Context, name, hash, message string) (string, error) {
	if err := CheckNewTagName(name); err != nil {
		return "", err
	}
	signs, err := r.TagSigns(ctx)
	if err != nil {
		return "", err
	}
	if signs && strings.TrimSpace(message) == "" {
		return "", ErrTagSignNeedsMessage
	}
	existing, err := r.readRef(ctx, "refs/tags/"+name)
	if err != nil {
		return "", err
	}
	if existing != "" {
		return "", &TagExistsError{Name: name}
	}
	head, err := r.Head(ctx)
	if err != nil {
		return "", err
	}
	if head.Hash == "" {
		return "", ErrNoHeadCommit
	}
	if head.Hash != hash {
		return "", ErrHeadChanged
	}
	args := []string{"tag"}
	stdin := ""
	if strings.TrimSpace(message) != "" {
		args = append(args, "--cleanup=whitespace", "-F", "-")
		stdin = message
	}
	// No -a: with -F git makes an annotated tag itself, and -a would turn off tag.forceSignAnnotated.
	// GIT_EDITOR: git asks an editor for the message when tag.gpgSign becomes true after the check above.
	out, err := r.runWrite(withoutTTYHint(ctx), stdin, []string{"LC_ALL=C", "GIT_EDITOR=false"}, append(args, "--end-of-options", name, hash)...)
	var ge *Error
	if errors.As(err, &ge) && tagSignFailed(ge.Stderr) {
		return out, &TagSignError{}
	}
	return out, err
}

// TagSigns reports whether tag.gpgSign is true for the repository.
func (r *Repo) TagSigns(ctx context.Context) (bool, error) {
	args := []string{"config", "--type=bool", "--get", "tag.gpgSign"}
	res, err := r.result(ctx, args...)
	if err != nil {
		return false, err
	}
	switch res.ExitCode {
	case 0:
		return strings.TrimSpace(string(res.Stdout)) == "true", nil
	case 1:
		return false, nil
	}
	return false, newError(args, res)
}

// tagSignFailed reads the English text of git (LC_ALL=C) for a failure of the signature.
func tagSignFailed(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		for _, p := range []string{"error: unable to sign the tag", "fatal: unable to sign the tag", "error: gpg failed to sign the data"} {
			if strings.HasPrefix(line, p) {
				return true
			}
		}
	}
	return false
}
