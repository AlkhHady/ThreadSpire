package console

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"threadspire/internal/module"
	"threadspire/internal/session"
	"threadspire/internal/storage"
)

type execFunc func(context.Context, module.Config, io.Writer, io.Writer) error

func (f execFunc) Execute(ctx context.Context, cfg module.Config, stdout, stderr io.Writer) error {
	return f(ctx, cfg, stdout, stderr)
}

func TestRunAndBanner(t *testing.T) {
	t.Run("non-interactive run", func(t *testing.T) {
		cfg := filepath.Join(t.TempDir(), "config")
		switch runtime.GOOS {
		case "windows":
			t.Setenv("APPDATA", cfg)
		case "darwin":
			t.Setenv("HOME", cfg)
		default:
			t.Setenv("XDG_CONFIG_HOME", cfg)
		}
		var out bytes.Buffer
		if err := Run(io.NopCloser(strings.NewReader("\nversion\n")), &out); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if !strings.Contains(got, "[+]Version:1.0.0") || !strings.Contains(got, "[+]Author: Alkhalifi Zikri Hady") || strings.Count(got, "ThreadSpire v1.0.0") != 1 {
			t.Fatalf("unexpected output: %q", got)
		}
	})

	t.Run("banner ansi and prompt colors", func(t *testing.T) {
		var plain bytes.Buffer
		if err := printBanner(&plain, false, "xterm", "truecolor", ""); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(plain.String(), "\x1b[") {
			t.Fatalf("expected plain banner without escapes: %q", plain.String())
		}

		var basic bytes.Buffer
		if err := printBanner(&basic, true, "xterm", "", ""); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(basic.String(), "38;2;") || !strings.Contains(basic.String(), "\x1b[32m[+]Author:") {
			t.Fatalf("unexpected basic color banner: %q", basic.String())
		}

		for _, tc := range []struct {
			name, term, colorTerm, noColor string
			tty                            bool
			want                           string
		}{
			{"truecolor", "xterm-256color", "truecolor", "", true, "\x1b[38;2;229;72;77m"},
			{"basic", "xterm", "", "", true, "\x1b[31m"},
			{"no_color", "xterm", "", "1", true, ""},
			{"dumb", "dumb", "", "", true, ""},
			{"pipe", "xterm", "", "", false, ""},
		} {
			if got := promptColor(tc.tty, tc.term, tc.colorTerm, tc.noColor); got != tc.want {
				t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
			}
		}
	})

	t.Run("dynamic prompt", func(t *testing.T) {
		c := newConsole(nil, io.Discard, io.Discard, nil)
		defer c.sessions.Close()
		if got := c.prompt(); got != "tsp> " {
			t.Fatalf("initial prompt = %q", got)
		}
		_ = c.registry.Register(module.Module{
			ID: "recon/probe", Name: "Probe", Category: "recon", Description: "Host probe.", Status: module.StatusImplemented,
		})
		if err := c.execute("select recon/probe"); err != nil {
			t.Fatal(err)
		}
		if got := c.prompt(); got != "tsp[recon/probe]> " {
			t.Fatalf("selected prompt = %q", got)
		}
		if err := c.execute("deselect"); err != nil {
			t.Fatal(err)
		}
		if got := c.prompt(); got != "tsp> " {
			t.Fatalf("deselected prompt = %q", got)
		}
	})
}

func TestParser(t *testing.T) {
	got, err := parseInput(`set title "two words" path\ with\ spaces "" 'literal\path'`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"set", "title", "two words", "path with spaces", "", `literal\path`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}

	got, err = parseInput(`cd "C:\Users\operator"`)
	if err != nil || len(got) != 2 || got[1] != `C:\Users\operator` {
		t.Fatalf("quoted backslash = %#v, %v", got, err)
	}

	if got, err := parseInput(" \t\n"); err != nil || len(got) != 0 {
		t.Fatalf("whitespace = %#v, %v", got, err)
	}
	for _, bad := range []string{`set "unclosed`, `set trailing\`} {
		if _, err := parseInput(bad); err == nil {
			t.Errorf("accepted malformed input %q", bad)
		}
	}
}

func TestDispatchAndNative(t *testing.T) {
	t.Run("precedence and routing", func(t *testing.T) {
		var out bytes.Buffer
		c := newConsole(nil, &out, io.Discard, nil)
		defer c.sessions.Close()
		nativeCalled := false
		var nativeInput string
		c.native = func(_ context.Context, in string) error {
			nativeCalled = true
			nativeInput = in
			return nil
		}

		if err := c.execute("version"); err != nil || nativeCalled || !strings.Contains(out.String(), "ThreadSpire v1.0.0") {
			t.Fatalf("version: native=%v out=%q err=%v", nativeCalled, out.String(), err)
		}
		if err := c.execute("version extra"); err == nil || nativeCalled {
			t.Fatalf("bad internal arg fell through: err=%v native=%v", err, nativeCalled)
		}
		if err := c.execute(`grep "unfinished`); err == nil || nativeCalled {
			t.Fatalf("malformed quote fell through: err=%v native=%v", err, nativeCalled)
		}

		raw := `grep "two words" file.txt`
		if err := c.execute(raw); err != nil || !nativeCalled || nativeInput != raw {
			t.Fatalf("native pass-through failed: called=%v got=%q err=%v", nativeCalled, nativeInput, err)
		}
	})

	t.Run("help coverage", func(t *testing.T) {
		var out bytes.Buffer
		c := newConsole(nil, &out, io.Discard, nil)
		defer c.sessions.Close()
		if err := c.execute("help"); err != nil {
			t.Fatal(err)
		}
		help := out.String()
		for _, cmd := range []string{
			"help", "viewer", "version", "clear", "exit", "status", "config", "cd",
			"catalog", "search", "inspect", "select", "deselect", "categories",
			"configure", "set", "unset", "reset", "arguments", "validate", "execute",
			"sessions", "activity", "session info", "session logs", "session stop",
			"results", "result inspect", "artifacts", "artifact inspect", "export",
		} {
			if !helpHas(help, cmd) {
				t.Errorf("help missing %q", cmd)
			}
		}
	})

	t.Run("native shell and cd", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := executeNative(context.Background(), `printf 'out'; printf 'err' >&2`, strings.NewReader(""), &stdout, &stderr); err != nil || stdout.String() != "out" || stderr.String() != "err" {
			t.Fatalf("native io: out=%q errOut=%q err=%v", stdout.String(), stderr.String(), err)
		}
		if err := executeNative(context.Background(), "exit 17", strings.NewReader(""), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "17") {
			t.Fatalf("exit code err = %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if err := executeNative(ctx, "sleep 5", strings.NewReader(""), io.Discard, io.Discard); err != nil {
			t.Fatalf("cancel err = %v", err)
		}

		orig, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		defer os.Chdir(orig)

		home := t.TempDir()
		t.Setenv("HOME", home)
		c := newConsole(nil, io.Discard, io.Discard, nil)
		defer c.sessions.Close()
		if err := c.execute("cd ~"); err != nil {
			t.Fatal(err)
		}
		if wd, _ := os.Getwd(); filepath.Clean(wd) != filepath.Clean(home) {
			t.Fatalf("cd ~ got %q, want %q", wd, home)
		}
		if err := c.execute("cd a b"); err == nil {
			t.Fatal("expected error for extra cd argument")
		}
	})
}

func TestModuleAndOptionFlow(t *testing.T) {
	var out bytes.Buffer
	c := newConsole(nil, &out, &out, nil)
	defer c.sessions.Close()

	minPort, maxPort := 1, 65535
	_ = c.registry.Register(module.Module{
		ID: "recon/probe", Name: "Probe", Category: "recon", Description: "Probe host.", Status: module.StatusImplemented,
		Options: []module.Option{
			{Name: "TARGET", Description: "Target.", Type: module.OptString, Layer: module.LayerStd, Required: true},
			{Name: "PORT", Description: "Port.", Type: module.OptInteger, Layer: module.LayerStd, Default: "443", Min: &minPort, Max: &maxPort},
			{Name: "TOKEN", Description: "Token.", Type: module.OptString, Layer: module.LayerAdv, Sensitive: true},
		},
		Executor: execFunc(func(_ context.Context, cfg module.Config, stdout, _ io.Writer) error {
			fmt.Fprintf(stdout, "target=%s\n", cfg.Options["TARGET"])
			return nil
		}),
	})
	_ = c.registry.Register(module.Module{
		ID: "recon/off", Name: "Off", Category: "recon", Description: "Disabled.", Status: module.StatusUnavailable,
	})

	if err := c.execute("select recon/off"); err == nil {
		t.Fatal("selected unavailable module")
	}
	for _, cmd := range []string{
		"categories", "catalog", "search probe", "inspect recon/probe",
		"select recon/probe", "set TARGET example.com", "set PORT 8443", "unset PORT",
		"set TOKEN test-secret", `arguments --flag "two words"`, "configure", "validate", "execute",
	} {
		if err := c.execute(cmd); err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
	}
	if _, err := c.sessions.Wait("S000001"); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"sessions", "session info S000001", "session logs S000001", "activity"} {
		if err := c.execute(cmd); err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
	}
	got := out.String()
	if strings.Contains(got, "test-secret") || !strings.Contains(got, "[redacted]") || !strings.Contains(got, "target=example.com") {
		t.Fatalf("unexpected flow output: %q", got)
	}
}

func TestExecutionValidationAndIsolation(t *testing.T) {
	c := newConsole(nil, io.Discard, io.Discard, nil)
	defer c.sessions.Close()

	called := make(chan struct{}, 1)
	received := make(chan module.Config, 1)
	_ = c.registry.Register(module.Module{
		ID: "recon/one", Name: "One", Category: "recon", Description: "First.", Status: module.StatusImplemented,
		Options: []module.Option{{Name: "TARGET", Description: "Target.", Type: module.OptString, Layer: module.LayerStd, Required: true}},
		Executor: execFunc(func(_ context.Context, cfg module.Config, _, _ io.Writer) error {
			called <- struct{}{}
			received <- cfg
			return errors.New("fail")
		}),
	})
	_ = c.registry.Register(module.Module{
		ID: "recon/two", Name: "Two", Category: "recon", Description: "Second.", Status: module.StatusImplemented,
		Options: []module.Option{{Name: "TARGET", Description: "Target.", Type: module.OptString, Layer: module.LayerStd}},
	})

	_ = c.execute("select recon/one")
	_ = c.execute("execute")
	s1, _ := c.sessions.Wait("S000001")
	if s1.Status != session.StatusFailed || !strings.Contains(s1.Error, "TARGET is required") {
		t.Fatalf("expected validation failure, got %#v", s1)
	}
	select {
	case <-called:
		t.Fatal("executor ran despite missing required option")
	default:
	}

	_ = c.execute("select recon/two")
	_ = c.execute("set TARGET other.example")
	_ = c.execute("select recon/one")
	_ = c.execute("set TARGET one.example")
	_ = c.execute("execute")
	_, _ = c.sessions.Wait("S000002")
	if cfg := <-received; cfg.Options["TARGET"] != "one.example" {
		t.Fatalf("leaked config: %#v", cfg)
	}
}

func TestResultCommands(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	res, err := store.Save(storage.SessionInput{
		ID: "S000001", ModuleID: "recon/probe", EndTime: time.Now().UTC(), Status: "completed", Summary: "ok",
	}, "output bytes")
	if err != nil {
		t.Fatal(err)
	}
	arts, _ := store.ListArtifacts()

	var out bytes.Buffer
	c := newConsole(nil, &out, io.Discard, store)
	defer c.sessions.Close()

	dstRes := filepath.Join(t.TempDir(), "result.json")
	dstArt := filepath.Join(t.TempDir(), "output.log")
	for _, cmd := range []string{
		"results", "result inspect " + res.ID,
		"artifacts", "artifact inspect " + arts[0].ID,
		"export result " + res.ID + " " + dstRes,
		"export artifact " + arts[0].ID + " " + dstArt,
	} {
		if err := c.execute(cmd); err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
	}
	if data, err := os.ReadFile(dstArt); err != nil || string(data) != "output bytes" {
		t.Fatalf("exported artifact = %q, err = %v", data, err)
	}
}

func helpHas(help, command string) bool {
	for _, line := range strings.Split(help, "\n") {
		entry := strings.TrimSpace(strings.SplitN(line, ":", 2)[0])
		if entry == command || strings.HasPrefix(entry, command+" ") {
			return true
		}
	}
	return false
}
