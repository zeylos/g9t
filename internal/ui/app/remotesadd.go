package app

import (
	"context"
	"errors"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/text"
)

const addRemoteFlow = "Add remote"

// remoteAddState is the input state of the two prompts of an add: the URL, then the name.
type remoteAddState struct {
	screen *remotesScreen
	in     *chrome.Input
	url    string
	naming bool
}

func (s *remotesScreen) startAdd(a *Model) tea.Cmd {
	a.input = &remoteAddState{screen: s, in: chrome.NewInput(a.th, "URL: ")}
	return nil
}

func (s *remoteAddState) askURL(a *Model) {
	s.naming = false
	s.in = chrome.NewInput(a.th, "URL: ")
	s.in.SetValue(s.url)
}

func (s *remoteAddState) askName(a *Model, name string) {
	s.naming = true
	s.in = chrome.NewInput(a.th, "Name: ")
	s.in.SetValue(name)
}

func (s *remoteAddState) update(a *Model, msg tea.Msg) tea.Cmd {
	switch s.in.Update(msg) {
	case chrome.Cancelled:
		if s.naming {
			s.askURL(a)
			return nil
		}
		a.closeInput()
	case chrome.Submitted:
		if s.naming {
			return s.submitName(a)
		}
		return s.submitURL(a)
	}
	return nil
}

func (s *remoteAddState) submitURL(a *Model) tea.Cmd {
	url := strings.TrimSpace(s.in.Value())
	if err := checkAddURL(url); err != nil {
		return a.warn(err.Error())
	}
	if s.screen.firstPending() {
		return a.warn(viewLoadingText)
	}
	s.url = url
	s.askName(a, git.ProposeRemoteName(url, s.screen.names()))
	return nil
}

func (s *remoteAddState) submitName(a *Model) tea.Cmd {
	if s.screen.firstPending() {
		return a.warn(viewLoadingText)
	}
	name := s.in.Value()
	if err := git.CheckNewRemoteName(name, s.screen.names()); err != nil {
		return a.warn(err.Error())
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	a.closeInput()
	return a.startOp(s.screen.addOp(a, name, s.url))
}

func (s *remotesScreen) names() []string {
	names := make([]string, len(s.remotes))
	for i, r := range s.remotes {
		names[i] = r.Name
	}
	return names
}

func checkAddURL(url string) error {
	url = strings.TrimSpace(url)
	switch {
	case url == "":
		return git.ErrEmptyRemoteURL
	case strings.ContainsFunc(url, unicode.IsControl):
		return git.ErrControlInRemoteURL
	}
	return nil
}

// hideAddURL hides the password of the URL in the output and in the error: git prints the URL. RemoteAdd already does it.
func hideAddURL(out string, err error, url string) (string, error) {
	hide := func(s string) string { return git.HideURL(s, url) }
	out = hide(out)
	if err == nil || hide(err.Error()) == err.Error() {
		return out, err
	}
	var ge *git.Error
	if errors.As(err, &ge) {
		clean := *ge
		clean.Stderr = hide(ge.Stderr)
		clean.Args = make([]string, len(ge.Args))
		for i, arg := range ge.Args {
			clean.Args[i] = hide(arg)
		}
		return out, &clean
	}
	return out, errors.New(hide(err.Error()))
}

// addRefused reports whether err says that the add did not start because the state of the remotes changed.
func addRefused(err error) bool {
	var taken *git.RemoteNameTakenError
	var bad *git.NewRemoteNameError
	var overlap *git.RemoteNameOverlapError
	return errors.Is(err, git.ErrEmptyRemoteURL) || errors.Is(err, git.ErrControlInRemoteURL) ||
		errors.As(err, &taken) || errors.As(err, &bad) || errors.As(err, &overlap)
}

func (s *remotesScreen) addOp(a *Model, name, url string) op {
	repo := a.repo
	return op{
		label:   addRemoteFlow,
		refresh: refreshRefs,
		run: func(ctx context.Context) (string, error) {
			out, err := repo.RemoteAdd(ctx, name, url)
			return hideAddURL(out, err, url)
		},
		success: func(a *Model, _ string) tea.Cmd {
			s.focusAfterLoad = name
			return a.info("Added remote " + text.Clean(name))
		},
	}
}
