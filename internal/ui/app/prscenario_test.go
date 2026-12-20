package app

import (
	"testing"

	"github.com/zeylos/g9t/internal/forge/forgetest"
)

func TestScenarioPullRequest(t *testing.T) {
	slow(t)
	e := newPREnv(t, prRemoteURL)
	gh := forgetest.NewFakeTool(t, "gh").UsePATH()
	e.answerToolThreads(gh)
	gh.Reply("*auth token*", "token\n")
	gh.Reply("*pr list*", e.ghList(e.head))
	s := startScenario(t, e.repo)
	s.see("Working tree is clean")
	s.command("pr")
	s.see("#7 Add login", "alice", "feat/login", "View: pr(2)", "Base: main", "Compare: #7 feat/login")
	s.keys("<CR>")
	s.see("View: pr(2) > diff(2)", "a.txt M", "b.txt A", "Compare: #7 feat/login", "TWO")
	s.gone("c.txt")
	s.keys("<Esc>")
	s.see("View: pr(2)", "#8 Draft: Other work")
	for _, c := range gh.Calls() {
		if len(c.Args) == 0 {
			t.Error("a call without arguments")
		}
	}
}

func TestScenarioSubmitReview(t *testing.T) {
	slow(t)
	e := newPREnv(t, prRemoteURL)
	gh := forgetest.NewFakeTool(t, "gh").UsePATH()
	e.answerToolThreads(gh)
	gh.Reply("*auth token*", "token\n")
	gh.Reply("*pr list*", e.ghList(e.head))
	gh.Reply("*headRefOid*", `{"headRefOid":"`+e.head+`"}`+"\n")
	gh.Reply("*POST*", `{"id":1,"html_url":"https://github.com/acme/tool/pull/7#pullrequestreview-1"}`+"\n")
	s := startScenario(t, e.repo)
	s.see("Working tree is clean")
	s.command("pr")
	s.see("#7 Add login")
	s.keys("<CR>")
	s.see("View: pr(2) > diff(2)", "TWO")
	s.keys("gg", "c")
	s.typeText("Looks fine")
	s.keys("<C-s>")
	s.see("draft · L1")
	s.keys("<C-s>")
	s.see("Send the draft comments to the forge as a comment")
	s.keys("c")
	s.see("Review of #7: comment")
	s.typeText("Please check.")
	s.keys("<C-s>")
	s.see("Submit the review?", "GitHub github.com/acme/tool #7 Add login", "Verdict: comment", "1 inline comment")
	s.keys("y")
	s.see("Review sent: #7 comment, 1 inline comment")
	var body string
	for _, c := range gh.Calls() {
		for _, a := range c.Args {
			if a == "POST" {
				body = string(c.Stdin)
			}
		}
	}
	want := `{"commit_id":"` + e.head + `","event":"COMMENT","body":"Please check.","comments":[{"path":"a.txt","body":"Looks fine","line":1,"side":"RIGHT"}]}`
	if body != want {
		t.Errorf("body\n got %s\nwant %s", body, want)
	}
}
