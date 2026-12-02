package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/zeylos/g9t/internal/forge"
	"github.com/zeylos/g9t/internal/git"
	"github.com/zeylos/g9t/internal/review"
	"github.com/zeylos/g9t/internal/ui/chrome"
)

// forgeClient is the forge of the remote origin. The model caches it for the session.
type forgeClient struct {
	f    forge.Forge
	repo forge.Repo
}

// mainKey names the target of a main text draft. The host is in lower case.
type mainKey struct {
	host, repo string
	number     int
}

func mainKeyOf(t review.Target) mainKey {
	return mainKey{host: strings.ToLower(t.Host), repo: t.Repo, number: t.Number}
}

// forgeState is the forge part of the model. clients holds one client for each kind, so a command never gets the client of the other kind.
// last is the kind of the table that the user opened most recently.
// drafts holds the main text of the reviews that the user did not send. It lives for the session and is not saved to disk.
type forgeState struct {
	clients map[forge.Kind]*forgeClient
	last    forge.Kind
	drafts  map[mainKey]string
	// approved holds the heads that a submit approved on GitLab while its text failed. urls holds the URL of the last sent review.
	approved map[headKey]bool
	urls     map[mainKey]string
}

func (f *forgeState) setClient(c *forgeClient) {
	if f.clients == nil {
		f.clients = map[forge.Kind]*forgeClient{}
	}
	f.clients[c.repo.Kind] = c
}

func (f *forgeState) dropClient(kind forge.Kind) { delete(f.clients, kind) }

func (f *forgeState) dropAllClients() { clear(f.clients) }

type headKey struct {
	pr   mainKey
	head string
}

func (f *forgeState) approvedHere(pc *prContext) bool {
	return f.approved[headKey{mainKeyOf(pc.target), pc.headSHA}]
}

func (f *forgeState) markApproved(pc *prContext) {
	if f.approved == nil {
		f.approved = map[headKey]bool{}
	}
	f.approved[headKey{mainKeyOf(pc.target), pc.headSHA}] = true
}

func (f *forgeState) setReviewURL(t review.Target, url string) {
	if f.urls == nil {
		f.urls = map[mainKey]string{}
	}
	f.urls[mainKeyOf(t)] = url
}

func (f *forgeState) reviewURL(t review.Target) string { return f.urls[mainKeyOf(t)] }

// nounNow is the word of the forge that the user works with: the pull request on the stack, else the kind of the last table.
func (a *Model) nounNow() string {
	if pc := a.stackPR(); pc != nil {
		return pc.noun()
	}
	if a.fg.last != "" {
		return a.fg.last.Noun()
	}
	return forge.GitHub.Noun()
}

func (f *forgeState) mainDraft(t review.Target) string { return f.drafts[mainKeyOf(t)] }

func (f *forgeState) setMainDraft(t review.Target, text string) {
	if text == "" {
		delete(f.drafts, mainKeyOf(t))
		return
	}
	if f.drafts == nil {
		f.drafts = map[mainKey]string{}
	}
	f.drafts[mainKeyOf(t)] = text
}

const forgeRemote = "origin"

// detectForge reads the URL of the remote origin and builds the client of the given kind. It runs in a command.
func detectForge(ctx context.Context, repo *git.Repo, kind forge.Kind, runner forge.Runner) (*forgeClient, error) {
	url, err := repo.RemoteURL(ctx, forgeRemote)
	if err != nil {
		return nil, err
	}
	fr, err := forge.Detect(forgeRemote, url, kind)
	if err != nil {
		return nil, err
	}
	f, err := forge.New(fr, forge.InDir(runner, repo.Root()))
	if err != nil {
		return nil, err
	}
	return &forgeClient{f: f, repo: fr}, nil
}

// clientOr returns a function for a command: the cached client of the kind, or a new detection.
func (a *Model) clientOr(kind forge.Kind) func(ctx context.Context) (*forgeClient, error) {
	cached, repo, runner := a.fg.clients[kind], a.repo, a.forgeRunner
	return func(ctx context.Context) (*forgeClient, error) {
		if cached != nil {
			return cached, nil
		}
		return detectForge(ctx, repo, kind, runner)
	}
}

// forgeFail shows the first line of the error in the message row and the full text in the output view.
func (a *Model) forgeFail(what string, err error) tea.Cmd {
	line, full := forge.Describe(err)
	var noRemote *git.RemoteNotFoundError
	quiet := errors.Is(err, forge.ErrNoTool) || errors.Is(err, forge.ErrNoForge) || errors.As(err, &noRemote)
	kind := chrome.Failure
	if quiet {
		kind = chrome.Warning
	}
	cmd := a.setMessage(kind, line)
	full = strings.TrimSpace(full)
	if !strings.Contains(full, "\n") || a.stackLocked() {
		return cmd
	}
	out := newTextScreen(a, "output", "output", what+"\n\n"+full)
	if t, ok := a.top().(*textScreen); ok && t.name() == "output" && t.content == out.content {
		return cmd
	}
	return tea.Batch(cmd, a.push(out))
}

const maxRefRemote = 80

// refRemote writes each byte outside [A-Za-z0-9_-] as %XX, so the name is safe in a ref and two remote names never give one component.
// A name that is longer than maxRefRemote after the encoding becomes a prefix, "+" and a hash.
func refRemote(remote string) string {
	var b strings.Builder
	for i := 0; i < len(remote); i++ {
		c := remote[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	if b.Len() <= maxRefRemote {
		return b.String()
	}
	sum := sha256.Sum256([]byte(remote))
	return b.String()[:48] + "+" + hex.EncodeToString(sum[:8])
}

// prHeadRef is the private ref that keeps the objects of the head of a pull request alive.
func prHeadRef(remote string, number int) string {
	return "refs/g9t/pr/" + refRemote(remote) + "/" + strconv.Itoa(number)
}

// prNumber returns the number as the user reads it: "#12" or "!12".
func prNumber(t review.Target) string {
	prefix := forge.GitHub.Prefix()
	if t.Forge == review.ForgeGitLab {
		prefix = forge.GitLab.Prefix()
	}
	return prefix + strconv.Itoa(t.Number)
}
