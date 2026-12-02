package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Sentinel errors. Use errors.Is to test for them.
var (
	ErrNoTool         = errors.New("tool is not installed")
	ErrNoLogin        = errors.New("no login")
	ErrNoForge        = errors.New("no forge for the remote")
	ErrNotImplemented = errors.New("not implemented")
	ErrOutputTooLarge = errors.New("output is too large")
	ErrUnknownResult  = errors.New("the result is not known")
)

// UnknownResultError says that a write request ended by a cancel or a time-out, so the forge may have stored the change.
// It matches ErrUnknownResult and wraps the context error.
type UnknownResultError struct{ Err error }

func (e *UnknownResultError) Error() string {
	const guidance = "The result is not known. Check the review on the forge before you submit again."
	if e.Err == nil || errors.Is(e.Err, context.Canceled) || errors.Is(e.Err, context.DeadlineExceeded) {
		return guidance
	}
	line, _ := Describe(e.Err)
	return strings.TrimSuffix(line, ".") + ". " + guidance
}

func (e *UnknownResultError) Unwrap() error { return e.Err }

func (e *UnknownResultError) Is(target error) bool { return target == ErrUnknownResult }

// NotSentError says that a cancel or a stop came before the tool started, so the request was not sent.
type NotSentError struct{ Err error }

func (e *NotSentError) Error() string { return e.Err.Error() }

func (e *NotSentError) Unwrap() error { return e.Err }

// definiteFailure reports whether err proves that a write request did not take effect. A 5xx status is no proof.
func definiteFailure(err error) bool {
	var api *APIError
	var login *LoginError
	var start *StartError
	var notSent *NotSentError
	if errors.As(err, &api) && api.Status >= 400 && api.Status <= 499 {
		return true
	}
	return errors.As(err, &login) || errors.As(err, &start) || errors.As(err, &notSent) || errors.Is(err, ErrNoTool)
}

func stripUnknown(err error) error {
	var unknown *UnknownResultError
	if errors.As(err, &unknown) && unknown.Err != nil {
		return unknown.Err
	}
	return err
}

// unknownIfUnsure returns err when it proves that the write did not take effect or already is an unknown result. Else it wraps err in *UnknownResultError.
func unknownIfUnsure(err error) error {
	if err == nil || definiteFailure(err) || errors.Is(err, ErrUnknownResult) {
		return err
	}
	return &UnknownResultError{Err: err}
}

// NoToolError says that the tool is not in PATH. It matches ErrNoTool.
type NoToolError struct{ Tool string }

func (e *NoToolError) Error() string { return e.Tool + " is not installed" }

func (e *NoToolError) Is(target error) bool { return target == ErrNoTool }

// StartError says that the operating system did not start the tool, so the request was not sent.
type StartError struct {
	Tool string
	Err  error
}

func (e *StartError) Error() string { return e.Tool + " did not start: " + e.Err.Error() }

func (e *StartError) Unwrap() error { return e.Err }

// LoginError says that the tool has no usable login for the host. It matches ErrNoLogin.
type LoginError struct {
	Tool string
	Host string
	// Text is the output of the tool.
	Text string
}

func (e *LoginError) Error() string {
	msg := e.Tool + " has no login"
	if e.Host != "" {
		msg += " for " + e.Host
	}
	return msg + ". Run: " + e.Tool + " auth login" + hostFlag(e.Host)
}

func hostFlag(host string) string {
	if host == "" {
		return ""
	}
	return " --hostname " + host
}

func (e *LoginError) Is(target error) bool { return target == ErrNoLogin }

// NoForgeError says that g9t cannot read a host and a repository from the URL of a remote. It matches ErrNoForge.
type NoForgeError struct{ Remote string }

func (e *NoForgeError) Error() string {
	return "g9t cannot read a host and a repository from the URL of the remote " + e.Remote + "."
}

func (e *NoForgeError) Is(target error) bool { return target == ErrNoForge }

// WrongKindError says that a host did not answer as the forge of the tool. The remote can belong to the other forge.
// It wraps the cause, so errors.Is and errors.As see the cause.
type WrongKindError struct {
	Tool string
	Err  error
}

func (e *WrongKindError) Error() string { return e.Err.Error() }

func (e *WrongKindError) Unwrap() error { return e.Err }

func otherToolHint(tool string) string {
	switch tool {
	case "gh":
		return "If the remote is a GitLab, use :mr."
	case "glab":
		return "If the remote is a GitHub, use :pr."
	}
	return ""
}

// NotGitHubPathError says that a GitHub repository path does not have the form owner/name. It matches ErrNoForge.
type NotGitHubPathError struct{ Path string }

func (e *NotGitHubPathError) Error() string {
	return "The repository path " + e.Path + " is not a GitHub path (owner/name). If the remote is a GitLab, use :mr."
}

func (e *NotGitHubPathError) Is(target error) bool { return target == ErrNoForge }

// APIError is an error answer of the forge, as the tool reports it.
type APIError struct {
	Tool string
	// Status is the HTTP status. It is 0 when the tool gives none.
	Status  int
	Message string
	Details []string
}

func (e *APIError) Error() string {
	var b strings.Builder
	b.WriteString(e.Tool + ": " + e.Message)
	if e.Status > 0 {
		b.WriteString(" (HTTP " + strconv.Itoa(e.Status) + ")")
	}
	if len(e.Details) > 0 {
		b.WriteString(": " + strings.Join(e.Details, "; "))
	}
	return b.String()
}

// Is makes an HTTP 401 match ErrNoLogin.
func (e *APIError) Is(target error) bool {
	return target == ErrNoLogin && e.Status == http.StatusUnauthorized
}

// ExitError is a tool that exits with a non-zero code.
type ExitError struct {
	Tool   string
	Args   []string
	Code   int
	Stdout []byte
	Stderr []byte
}

func (e *ExitError) Error() string {
	msg := firstLine(string(e.Stderr))
	if msg == "" {
		msg = firstLine(string(e.Stdout))
	}
	if msg == "" {
		msg = "exit code " + strconv.Itoa(e.Code)
	}
	if strings.HasPrefix(msg, e.Tool+": ") {
		return msg
	}
	return e.Tool + ": " + msg
}

func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

const maxFullStdout = 8 << 10

// Describe turns an error into a line for the message row and a full text for the output view.
func Describe(err error) (line, full string) {
	if err == nil {
		return "", ""
	}
	var (
		apiErr  *APIError
		exitErr *ExitError
		loginE  *LoginError
	)
	var unknown *UnknownResultError
	var wrong *WrongKindError
	var startE *StartError
	switch {
	case errors.As(err, &wrong):
		line, full = Describe(wrong.Err)
		return line, full + "\n\n" + otherToolHint(wrong.Tool)
	case errors.As(err, &unknown):
		return unknown.Error(), unknown.Error()
	case errors.As(err, &startE):
		return startE.Error(), startE.Error()
	case errors.Is(err, context.Canceled):
		return "Canceled.", "Canceled."
	case errors.Is(err, context.DeadlineExceeded):
		return "The forge did not answer in time.", "The forge did not answer in time."
	case errors.As(err, &loginE):
		full = loginE.Error()
		if text := strings.TrimSpace(loginE.Text); text != "" {
			full += "\n\n" + text
		}
		if hint := otherToolHint(loginE.Tool); hint != "" {
			full += "\n\n" + hint
		}
		return loginE.Error(), full
	case errors.As(err, &apiErr):
		full = apiErr.Tool + ": " + apiErr.Message
		if apiErr.Status > 0 {
			full += " (HTTP " + strconv.Itoa(apiErr.Status) + ")"
		}
		for _, d := range apiErr.Details {
			full += "\n- " + d
		}
		return apiErr.Error(), full
	case errors.As(err, &exitErr):
		full = exitErr.Tool + " exited with code " + strconv.Itoa(exitErr.Code)
		if text := TrimLines(string(exitErr.Stderr)); text != "" {
			full += "\n\n" + text
		}
		if out := TrimLines(string(exitErr.Stdout)); out != "" {
			if len(out) > maxFullStdout {
				out = strings.ToValidUTF8(out[:maxFullStdout], "") + "\n..."
			}
			full += "\n\n" + out
		}
		return exitErr.Error(), full
	}
	text := err.Error()
	return firstLine(text), text
}

var (
	toolLine   = regexp.MustCompile(`^(?:gh|glab): (.*)$`)
	statusTail = regexp.MustCompile(`^(.*?) ?\(HTTP (\d{3})\)$`)
	statusOnly = regexp.MustCompile(`^HTTP (\d{3})$`)
)

// Classify turns a failed tool run into the most precise error. It returns other errors unchanged.
// The host is for the text of a login error.
func Classify(host string, err error) error {
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		return err
	}
	stderr := string(exitErr.Stderr)
	if exitErr.Tool == "gh" && exitErr.Code == 4 {
		return &LoginError{Tool: "gh", Host: host, Text: stderr}
	}

	var stderrMsg string
	var status int
	found := false
	for _, line := range strings.Split(stderr, "\n") {
		m := toolLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		found = true
		stderrMsg = m[1]
		if s := statusTail.FindStringSubmatch(stderrMsg); s != nil {
			stderrMsg = s[1]
			status, _ = strconv.Atoi(s[2])
		} else if s := statusOnly.FindStringSubmatch(stderrMsg); s != nil {
			stderrMsg = ""
			status, _ = strconv.Atoi(s[1])
		}
		break
	}

	body := parseBody(exitErr.Stdout)
	if status == 0 {
		status = body.status
	}
	if status > 0 || (found && (body.message != "" || len(body.details) > 0)) {
		msg := body.message
		if msg == "" && !strings.HasPrefix(stderrMsg, "map[") {
			msg = stderrMsg
		}
		if msg == "" {
			msg = http.StatusText(status)
		}
		if msg == "" {
			msg = "request failed"
		}
		return &APIError{Tool: exitErr.Tool, Status: status, Message: msg, Details: body.details}
	}
	if lower := strings.ToLower(stderr); strings.Contains(lower, "auth login") || strings.Contains(lower, "not been authenticated") {
		return &LoginError{Tool: exitErr.Tool, Host: host, Text: stderr}
	}
	return err
}

type bodyInfo struct {
	message string
	details []string
	status  int
}

func parseBody(stdout []byte) bodyInfo {
	var raw struct {
		Message any `json:"message"`
		Errors  any `json:"errors"`
		Error   any `json:"error"`
		Desc    any `json:"error_description"`
		Status  any `json:"status"`
	}
	var info bodyInfo
	if json.Unmarshal(stdout, &raw) != nil {
		return info
	}
	switch m := raw.Message.(type) {
	case string:
		info.message = oneLine(m)
	case []any:
		info.message = strings.Join(errorDetails(m), "; ")
	case map[string]any:
		info.details = append(info.details, flatten("", m)...)
	}
	info.details = append(info.details, errorDetails(raw.Errors)...)
	if s, ok := raw.Error.(string); ok && info.message == "" {
		info.message = oneLine(s)
		if d, ok := raw.Desc.(string); ok && d != "" {
			info.details = append(info.details, oneLine(d))
		}
	}
	switch s := raw.Status.(type) {
	case string:
		info.status, _ = strconv.Atoi(s)
	case float64:
		info.status = int(s)
	}
	return info
}

func errorDetails(v any) []string {
	switch e := v.(type) {
	case string:
		return []string{oneLine(e)}
	case []any:
		var out []string
		for _, item := range e {
			switch x := item.(type) {
			case string:
				out = append(out, oneLine(x))
			case map[string]any:
				if m, ok := x["message"].(string); ok {
					out = append(out, oneLine(m))
					continue
				}
				b, _ := json.Marshal(x)
				out = append(out, string(b))
			}
		}
		return out
	case map[string]any:
		return flatten("", e)
	}
	return nil
}

func flatten(prefix string, m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		name := k
		if prefix != "" {
			name = prefix + "." + k
		}
		switch x := m[k].(type) {
		case string:
			out = append(out, name+": "+oneLine(x))
		case []any:
			parts := make([]string, 0, len(x))
			for _, item := range x {
				parts = append(parts, oneLine(fmt.Sprint(item)))
			}
			out = append(out, name+": "+strings.Join(parts, ", "))
		case map[string]any:
			out = append(out, flatten(name, x)...)
		default:
			out = append(out, name+": "+fmt.Sprint(x))
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
