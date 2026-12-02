package git

import (
	"context"
	"errors"
	"strings"
)

// AuthorIdent returns the name and the email that git sets for a new author.
func (r *Repo) AuthorIdent(ctx context.Context) (name, email string, err error) {
	out, err := r.run(ctx, "var", "GIT_AUTHOR_IDENT")
	if err != nil {
		return "", "", errors.New("git has no author identity: " + identityReason(err))
	}
	line := strings.TrimSpace(string(out))
	open, end := strings.LastIndex(line, "<"), strings.LastIndex(line, ">")
	if open < 0 || end < open {
		return "", "", errors.New("git gave an unknown author identity: " + line)
	}
	name, email = strings.TrimSpace(line[:open]), strings.TrimSpace(line[open+1:end])
	if name == "" || email == "" {
		return "", "", errors.New("git has no author identity: the name or the email is empty")
	}
	return name, email, nil
}

func identityReason(err error) string {
	var ge *Error
	if errors.As(err, &ge) {
		if line := ge.FirstLine(); line != "" {
			return strings.TrimPrefix(line, "fatal: ")
		}
	}
	return err.Error()
}
