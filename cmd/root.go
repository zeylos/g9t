// Package cmd holds the command line of g9t.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/zeylos/g9t/internal/config"
	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/app"
)

// version is set by the Makefile with -ldflags "-X github.com/zeylos/g9t/cmd.version=...".
var version = "dev"

var stat = os.Stat

const longText = `g9t is a terminal user interface to review the changes of a git repository.

The directory is the repository to show. The default is the current directory.

Useful TUI commands (press : to open the prompt):
  :diff [<base> [<compare>]]   show a diff
  :branches                    show the branches
  :pr, :mr                     show the pull requests or merge requests
  :review                      show the comments of the local review

Press ? in the program to see the keys.
Configuration file: %s`

// usageError marks an error of the command line. It gives exit code 2.
type usageError struct{ error }

// quietUsageError is a usage error that prints one line and no usage text. It gives exit code 2.
type quietUsageError struct{ error }

// runError marks a runtime error. It gives exit code 1.
type runError struct{ error }

func buildVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:               "g9t [directory]",
		Short:             "A terminal user interface for git",
		Long:              fmt.Sprintf(longText, config.Path(os.Getenv)),
		Version:           buildVersion(),
		Args:              func(_ *cobra.Command, args []string) error { return checkArgs(args) },
		RunE:              func(c *cobra.Command, args []string) error { return runRoot(c, args) },
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.SetVersionTemplate("g9t {{.Version}}\n")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	root.AddCommand(newSequenceEditorCmd())
	// Cobra adds a help command when a sub-command exists. It would take the directory name "help".
	root.SetHelpCommand(&cobra.Command{Use: "g9t-help-unused", Hidden: true})
	return root
}

func checkArgs(args []string) error {
	if len(args) > 1 {
		return usageError{errors.New("at most one directory")}
	}
	return nil
}

func run(args []string, stdout, stderr io.Writer) int {
	root := newRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	if err == nil {
		return 0
	}
	var qe quietUsageError
	if errors.As(err, &qe) {
		fmt.Fprintln(stderr, "g9t:", err)
		return 2
	}
	var ue usageError
	if errors.As(err, &ue) {
		fmt.Fprintf(stderr, "g9t: %v\n\n%s", err, root.UsageString())
		return 2
	}
	fmt.Fprintln(stderr, "g9t:", err)
	return 1
}

func Execute() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func runRoot(c *cobra.Command, args []string) error {
	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}
	if info, err := stat(dir); errors.Is(err, os.ErrNotExist) {
		return runError{fmt.Errorf("%s: no such directory", dir)}
	} else if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return runError{fmt.Errorf("%s: %v", dir, err)}
	} else if !info.IsDir() {
		return runError{fmt.Errorf("%s: not a directory", dir)}
	}
	repo, err := git.Open(context.Background(), dir)
	if err != nil {
		if errors.Is(err, git.ErrNotRepository) {
			return runError{fmt.Errorf("not a git repository: %s", dir)}
		}
		return runError{err}
	}
	cfg, warnings, err := config.Load(config.Path(os.Getenv))
	detail := ""
	if err != nil {
		cfg = config.Default()
		short, full := err.Error(), err.Error()
		var se *config.SyntaxError
		if errors.As(err, &se) {
			short, full = se.Short(), se.Detail()
		}
		warnings = append([]string{"Config error: " + short}, warnings...)
		detail = full
	}
	exe, _ := os.Executable()
	model := app.New(app.Options{Executable: exe, Dir: dir, Repo: repo, Config: cfg, ConfigWarnings: warnings, ConfigDetail: detail, Getenv: os.Getenv, ForgeRunner: forge.ExecRunner{}})
	p := tea.NewProgram(model)
	defer quitOnHangup(p)()
	final, err := p.Run()
	shutdownModel(final, model)
	if err != nil {
		return runError{err}
	}
	return nil
}

// shutdownModel stops the work of the final model. A :cd replaces the first model, so the final model can differ from it.
func shutdownModel(final, first tea.Model) {
	m := final
	if m == nil {
		m = first
	}
	if s, ok := m.(interface{ Shutdown() }); ok {
		s.Shutdown()
	}
}
