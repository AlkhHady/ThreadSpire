package console

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"unicode"

	"github.com/chzyer/readline"

	"threadspire/internal/module"
	"threadspire/internal/storage"
)

const version = "1.0.0"

var ansiEscape = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

//go:embed banner.ans
var banner string

func Run(in io.Reader, out io.Writer) error {
	interactive := isTerminalReader(in) && isTerminalWriter(out)
	red := promptColor(interactive, os.Getenv("TERM"), os.Getenv("COLORTERM"), os.Getenv("NO_COLOR"))
	if err := printBanner(out, interactive, os.Getenv("TERM"), os.Getenv("COLORTERM"), os.Getenv("NO_COLOR")); err != nil {
		return err
	}

	store, err := storage.NewDefault()
	if err != nil {
		return fmt.Errorf("initialize result storage: %w", err)
	}
	c := newConsole(in, out, os.Stderr, store)
	defer c.sessions.Close()
	defer c.closeViewer()

	if err := module.LoadDir(c.registry, module.DefaultDir()); err != nil {
		return err
	}

	rl, err := readline.NewEx(&readline.Config{
		Prompt:          styled(c.prompt(), red),
		Stdin:           io.NopCloser(in),
		Stdout:          out,
		Stderr:          os.Stderr,
		FuncIsTerminal:  func() bool { return interactive },
		InterruptPrompt: "\n",
		EOFPrompt:       "\n",
	})
	if err != nil {
		return err
	}
	defer rl.Close()

	for !c.done {
		rl.SetPrompt(styled(c.prompt(), red))
		line, err := rl.Readline()
		if errors.Is(err, readline.ErrInterrupt) {
			continue
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := c.execute(line); err != nil {
			if _, writeErr := fmt.Fprintf(c.errOut, "error: %v\n", err); writeErr != nil {
				return writeErr
			}
		}
	}
	return nil
}

func (c *Console) prompt() string {
	if mod, ok := c.registry.Selected(); ok {
		return fmt.Sprintf("tsp[%s]> ", mod.ID)
	}
	return "tsp> "
}

func printBanner(out io.Writer, terminal bool, term, colorTerm, noColor string) error {
	trueColor := terminal && noColor == "" && term != "dumb" && (colorTerm == "truecolor" || colorTerm == "24bit")
	art := strings.TrimRight(banner, "\r\n")
	if !trueColor {
		art = ansiEscape.ReplaceAllString(art, "")
	}
	if _, err := io.WriteString(out, art+"\n\n"); err != nil {
		return err
	}
	green, reset := "", ""
	if terminal && noColor == "" && term != "dumb" {
		green = "\x1b[38;2;34;197;94m"
		if colorTerm != "truecolor" && colorTerm != "24bit" {
			green = "\x1b[32m"
		}
		reset = "\x1b[0m"
	}
	_, err := fmt.Fprintf(out, "%s[+]Author: Alkhalifi Zikri Hady%s\n%s[+]Version:%s%s\n%s[+]GitHub: https://github.com/AlkhHady%s\n%s[+]Copyright (c) 2026 AlkhHady%s\n\n", green, reset, green, version, reset, green, reset, green, reset)
	return err
}

func promptColor(terminal bool, term, colorTerm, noColor string) string {
	if !terminal || noColor != "" || term == "dumb" {
		return ""
	}
	if colorTerm == "truecolor" || colorTerm == "24bit" {
		return "\x1b[38;2;229;72;77m"
	}
	return "\x1b[31m"
}

func styled(text, color string) string {
	if color == "" {
		return text
	}
	return color + text + "\x1b[0m"
}

func isTerminalReader(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && readline.IsTerminal(int(f.Fd()))
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && readline.IsTerminal(int(f.Fd()))
}

func parseInput(input string) ([]string, error) {
	var args []string
	var tok strings.Builder
	var quote rune
	started, escaped := false, false

	for _, r := range input {
		if escaped {
			if quote == '"' && r != '"' && r != '\\' {
				tok.WriteRune('\\')
			}
			tok.WriteRune(r)
			escaped, started = false, true
			continue
		}
		if quote == '\'' {
			if r == quote {
				quote = 0
			} else {
				tok.WriteRune(r)
			}
			continue
		}
		if quote == '"' {
			switch r {
			case quote:
				quote = 0
			case '\\':
				escaped = true
			default:
				tok.WriteRune(r)
			}
			continue
		}
		switch {
		case r == '\\':
			escaped, started = true, true
		case r == '\'' || r == '"':
			quote, started = r, true
		case unicode.IsSpace(r):
			if started {
				args = append(args, tok.String())
				tok.Reset()
				started = false
			}
		default:
			tok.WriteRune(r)
			started = true
		}
	}

	if escaped {
		return nil, fmt.Errorf("unfinished escape")
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote")
	}
	if started {
		args = append(args, tok.String())
	}
	return args, nil
}

func executeNative(ctx context.Context, input string, stdin io.Reader, stdout, stderr io.Writer) error {
	shell, flag := nativeShell()
	cmd := exec.CommandContext(ctx, shell, flag, input)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("native command exited with status %d", exitErr.ExitCode())
		}
		return fmt.Errorf("could not run native command: %w", err)
	}
	return nil
}

func nativeShell() (string, string) {
	if runtime.GOOS == "windows" {
		if shell := os.Getenv("COMSPEC"); shell != "" {
			return shell, "/C"
		}
		return "cmd.exe", "/C"
	}
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell, "-c"
	}
	return "/bin/sh", "-c"
}
