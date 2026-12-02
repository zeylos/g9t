package cmd

import (
	"errors"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

var errSequenceArgs = quietUsageError{errors.New("sequence-editor needs a prepared file and a todo file. To open a directory with this name, write ./sequence-editor")}

var errTodoChanged = errors.New("the commits of the todo of git differ from the prepared commits: the history changed, nothing was changed")

var todoCommands = map[string]bool{
	"pick": true, "p": true, "reword": true, "r": true, "edit": true, "e": true,
	"squash": true, "s": true, "fixup": true, "f": true, "drop": true, "d": true,
}

var hexHash = regexp.MustCompile(`^[0-9a-f]+$`)

// todoCommits returns the commit hashes of the lines that pick a commit, in order.
func todoCommits(todo string) []string {
	var hashes []string
	for _, line := range strings.Split(todo, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") || !todoCommands[f[0]] {
			continue
		}
		hashes = append(hashes, strings.ToLower(f[1]))
	}
	return hashes
}

// sameCommits reports whether git lists the commits of the prepared todo in the same order. Git writes abbreviated hashes.
func sameCommits(prepared, gitTodo string) bool {
	want, got := todoCommits(prepared), todoCommits(gitTodo)
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if len(got[i]) < 4 || !hexHash.MatchString(got[i]) || !strings.HasPrefix(want[i], got[i]) {
			return false
		}
	}
	return true
}

func newSequenceEditorCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "sequence-editor <prepared file> <todo file>",
		Hidden:             true,
		DisableFlagParsing: true,
		SilenceUsage:       true,
		SilenceErrors:      true,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 2 {
				return errSequenceArgs
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			data, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			todo, err := os.ReadFile(args[1])
			if err != nil {
				return err
			}
			if !sameCommits(string(data), string(todo)) {
				return errTodoChanged
			}
			return os.WriteFile(args[1], data, 0o644)
		},
	}
}
