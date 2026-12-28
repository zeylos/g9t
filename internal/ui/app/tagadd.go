package app

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/ui/chrome"
	"github.com/zeylos/g9t/internal/ui/text"
)

const (
	addTagFlow    = "Add tag"
	tagTitleMax   = 40
	tagNotLoaded  = "The tags did not load."
	keyActTagSave = "act.tag.save"
)

// tagAddState is the input state of the prompt of an add. The box of the message follows it.
type tagAddState struct {
	screen *tableScreen
	in     *chrome.Input
}

func (s *tableScreen) startAddTag(a *Model) tea.Cmd {
	if s.loaded && s.data.head.Hash == "" {
		return a.warn(git.ErrNoHeadCommit.Error())
	}
	a.input = &tagAddState{screen: s, in: chrome.NewInput(a.th, "Tag name: ")}
	return nil
}

func (s *tagAddState) update(a *Model, msg tea.Msg) tea.Cmd {
	switch s.in.Update(msg) {
	case chrome.Cancelled:
		a.closeInput()
	case chrome.Submitted:
		return s.submit(a)
	}
	return nil
}

func (s *tagAddState) submit(a *Model) tea.Cmd {
	t := s.screen
	switch {
	case t.firstPending():
		return a.warn(viewLoadingText)
	case !t.loaded:
		return a.warn(tagNotLoaded)
	}
	name := s.in.Value()
	if err := t.checkNewTag(name); err != nil {
		return a.warn(err.Error())
	}
	head := t.data.head
	if head.Hash == "" {
		return a.warn(git.ErrNoHeadCommit.Error())
	}
	if a.opBusy() {
		return a.warn(opBusyText)
	}
	a.closeInput()
	title := "Tag " + text.Truncate(text.Clean(name), tagTitleMax) + " on " + head.Short + ": message, or empty for a lightweight tag"
	save := func(message string) tea.Cmd {
		if a.opBusy() {
			return a.boxRefuse(opBusyText)
		}
		tb := a.textBox()
		if tb == nil {
			return nil
		}
		tb.pending = true
		tb.key = keyActTagSave
		repo := a.repo
		return load(a, keyActTagSave, func(ctx context.Context) (tagSaveCheck, error) {
			signs, err := repo.TagSigns(ctx)
			return tagSaveCheck{screen: t, name: name, head: head, message: message, signs: signs}, err
		})
	}
	if !a.openTextBox(title, "", save) {
		a.input = s
		return nil
	}
	a.textBox().closeOnStack = true
	return nil
}

// tagSaveCheck is the result of the read of tag.gpgSign that precedes the add. The box stays open after a refusal.
type tagSaveCheck struct {
	screen  *tableScreen
	name    string
	head    git.Head
	message string
	signs   bool
}

var errTagBusy = errors.New(opBusyText)

func (a *Model) onTagSaveCheck(m loaded[tagSaveCheck]) tea.Cmd {
	if !a.current(m.key, m.seq) {
		return nil
	}
	if tb := a.textBox(); tb == nil || tb.key != m.key {
		return nil
	}
	v, err := m.value, m.err
	switch {
	case err != nil:
	case v.signs && strings.TrimSpace(v.message) == "":
		err = git.ErrTagSignNeedsMessage
	case a.opBusy():
		err = errTagBusy
	}
	if err != nil {
		a.boxResult(m.key, err)
		if errors.Is(err, errTagBusy) {
			return a.warn(opBusyText)
		}
		if t := refusalOf(err); t != "" {
			return a.warn(t)
		}
		return a.fail(addTagFlow, err)
	}
	o := v.screen.addTagOp(a, v.name, v.head, v.message)
	key, success := m.key, o.success
	o.success = func(a *Model, out string) tea.Cmd {
		a.boxResult(key, nil)
		return success(a, out)
	}
	o.failure = func(a *Model, _ string, err error) tea.Cmd { return a.tagBoxAfterFailure(key, err) }
	o.stopped = func(a *Model, _ string) tea.Cmd { return a.tagBoxAfterFailure(key, errTagBusy) }
	return a.startOp(o)
}

// tagBoxAfterFailure keeps the box with its text after a failed add. After HEAD changed, the title names the old commit, so the box closes and the kept keys drop.
func (a *Model) tagBoxAfterFailure(key string, err error) tea.Cmd {
	tb := a.textBox()
	ours := tb != nil && tb.saving && tb.key == key
	a.boxResult(key, err)
	if ours && errors.Is(err, git.ErrHeadChanged) {
		a.closeInput()
		return a.dropTypedNote()
	}
	return nil
}

func (s *tableScreen) checkNewTag(name string) error {
	if err := git.CheckNewTagName(name); err != nil {
		return err
	}
	for _, tag := range s.data.tags {
		if tag.Name == name {
			return &git.TagExistsError{Name: name}
		}
	}
	return nil
}

func (s *tableScreen) addTagOp(a *Model, name string, head git.Head, message string) op {
	repo := a.repo
	return op{
		label:   addTagFlow,
		refresh: refreshRefs,
		run: func(ctx context.Context) (string, error) {
			return repo.TagCreate(ctx, name, head.Hash, message)
		},
		success: func(a *Model, _ string) tea.Cmd {
			s.focusAfterLoad = "refs/tags/" + name
			return a.info("Added tag " + text.Clean(name) + " on " + head.Short)
		},
	}
}

// tagRefused reports whether err says that the add did not start because the name or HEAD is not good.
func tagRefused(err error) bool {
	var name *git.TagNameError
	var exists *git.TagExistsError
	var sign *git.TagSignError
	return errors.Is(err, git.ErrEmptyTagName) || errors.Is(err, git.ErrNoHeadCommit) || errors.Is(err, git.ErrHeadChanged) || errors.Is(err, git.ErrTagSignNeedsMessage) ||
		errors.As(err, &name) || errors.As(err, &exists) || errors.As(err, &sign)
}
