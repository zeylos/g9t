// Package forgetest holds fake tools for the tests of code that uses package forge.
//
// FakeRunner answers in memory and records each request:
//
//	fr := forgetest.NewFakeRunner(t)
//	fr.On(forgetest.Cmd("gh", "pr", "list"), forgetest.Out(`[]`))
//	fr.On(forgetest.Contains("gh", "reviews"), forgetest.FailWith(1,
//		`{"message":"Unprocessable Entity","errors":["bad line"]}`,
//		"gh: Unprocessable Entity (HTTP 422)"))
//	f, _ := forge.New(repo, fr)
//	// ... use f ...
//	req := fr.Calls()[0] // req.Tool, req.Args, req.Stdin, req.Env
//
// A request that no rule matches fails the test.
//
// NewFakeTool writes a real executable script named gh or glab. The script
// records its arguments and standard input and prints the reply of the first
// rule whose glob matches the arguments joined with spaces:
//
//	ft := forgetest.NewFakeTool(t, "gh").UsePATH()
//	ft.Reply("*pr list*", `[]`)
//	ft.ReplyExit("*reviews*", 1, `{"message":"Not Found"}`, "gh: Not Found (HTTP 404)")
//	// run g9t code that calls gh through forge.ExecRunner{}
//	calls := ft.Calls() // calls[0].Args, calls[0].Stdin, calls[0].Env
//
// A run with no matching rule prints a text on stderr and exits with 97.
package forgetest
