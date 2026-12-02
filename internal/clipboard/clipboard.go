package clipboard

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const timeout = 2 * time.Second

// Tool is a native clipboard program that reads the text on its standard input.
type Tool struct {
	Name string
	Args []string
}

// Detect returns the first clipboard tool that exists.
func Detect(goos string, getenv func(string) string, lookPath func(string) (string, error)) (Tool, bool) {
	var candidates []Tool
	if goos == "darwin" {
		candidates = append(candidates, Tool{Name: "pbcopy"})
	}
	if getenv("WAYLAND_DISPLAY") != "" {
		candidates = append(candidates, Tool{Name: "wl-copy"})
	}
	if getenv("DISPLAY") != "" {
		candidates = append(candidates,
			Tool{Name: "xclip", Args: []string{"-selection", "clipboard"}},
			Tool{Name: "xsel", Args: []string{"--clipboard", "--input"}})
	}
	if getenv("WSL_DISTRO_NAME") != "" {
		candidates = append(candidates, Tool{Name: "clip.exe"})
	}
	for _, t := range candidates {
		if _, err := lookPath(t.Name); err == nil {
			return t, true
		}
	}
	return Tool{}, false
}

// Copy runs the tool with text on its standard input.
func (t Tool) Copy(ctx context.Context, text string) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	errFile, err := os.CreateTemp("", "g9t-clipboard-*")
	if err != nil {
		return err
	}
	defer os.Remove(errFile.Name())
	defer errFile.Close()
	cmd := exec.CommandContext(ctx, t.Name, t.Args...)
	cmd.Stdin = strings.NewReader(text)
	cmd.Stderr = errFile
	cmd.WaitDelay = 100 * time.Millisecond
	if err := cmd.Run(); err != nil {
		msg, _ := os.ReadFile(errFile.Name())
		return fmt.Errorf("%s failed: %w: %s", t.Name, err, strings.TrimSpace(string(msg)))
	}
	return nil
}
