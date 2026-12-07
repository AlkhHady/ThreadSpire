package module

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func writeManifest(t *testing.T, dir, data string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "module.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestManifestCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test script requires Unix shell")
	}
	root := t.TempDir()
	modDir := filepath.Join(root, "recon", "echo")
	if err := os.MkdirAll(filepath.Join(modDir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(modDir, "bin", "capture")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\necho stderr-line >&2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, modDir, `{
  "id":"recon/echo","name":"Echo","category":"recon","description":"Command test.",
  "kind":"command","executable":"bin/capture","args":["--target","{TARGET}"],
  "options":[{"name":"TARGET","description":"Target value.","type":"string","layer":"standard","required":true}]
}`)
	reg := NewRegistry()
	if err := LoadDir(reg, root); err != nil {
		t.Fatal(err)
	}
	mod, ok := reg.Lookup("recon/echo")
	if !ok || mod.Status != StatusImplemented {
		t.Fatalf("loaded = %#v, %v", mod, ok)
	}
	var stdout, stderr bytes.Buffer
	res := Run(context.Background(), mod, Config{Options: map[string]string{"TARGET": "a b; rm -rf /"}}, &stdout, &stderr)
	if res.Status != ExecCompleted || res.Output.ExitCode == nil || *res.Output.ExitCode != 0 {
		t.Fatalf("result = %#v", res)
	}
	if stdout.String() != "--target\na b; rm -rf /\n" || stderr.String() != "stderr-line\n" {
		t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestManifestValidation(t *testing.T) {
	cases := map[string]string{
		"unknown option":      `{"id":"recon/bad","name":"Bad","category":"recon","description":"bad","kind":"command","executable":"echo","args":["{MISSING}"]}`,
		"path traversal":      `{"id":"recon/bad","name":"Bad","category":"recon","description":"bad","kind":"command","executable":"../../outside"}`,
		"shell executable":    `{"id":"recon/bad","name":"Bad","category":"recon","description":"bad","kind":"command","executable":"sh","args":["-c","echo {TARGET}"],"options":[{"name":"TARGET","description":"Target.","type":"string","layer":"standard"}]}`,
		"raw args with scope": `{"id":"recon/bad","name":"Bad","category":"recon","description":"bad","kind":"command","executable":"echo","append_raw_arguments":true,"scope":{"target_option":"TARGET","cidr_option":"SCOPE"},"options":[{"name":"TARGET","description":"IP.","type":"string","layer":"standard","required":true},{"name":"SCOPE","description":"CIDR.","type":"string","layer":"standard","required":true}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeManifest(t, filepath.Join(root, "recon", "bad"), body)
			if err := LoadDir(NewRegistry(), root); err == nil {
				t.Fatal("expected invalid manifest error")
			}
		})
	}
}

func TestRepoModules(t *testing.T) {
	reg := NewRegistry()
	if err := LoadDir(reg, filepath.Join("..", "..", "modules")); err != nil {
		t.Fatal(err)
	}
	if len(reg.List()) == 0 {
		t.Fatal("expected at least one module in repository modules directory")
	}
	if err := LoadDir(NewRegistry(), filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatalf("missing module dir should not fail: %v", err)
	}
}

func TestManifestScope(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test script requires Unix shell")
	}
	root := t.TempDir()
	modDir := filepath.Join(root, "recon", "scoped")
	marker := filepath.Join(t.TempDir(), "ran")
	if err := os.MkdirAll(modDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "tool"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, modDir, `{"id":"recon/scoped","name":"Scoped","category":"recon","description":"Scoped check.","kind":"command","executable":"./tool","scope":{"target_option":"TARGET","cidr_option":"SCOPE"},"options":[{"name":"TARGET","description":"IP.","type":"string","layer":"standard","required":true},{"name":"SCOPE","description":"CIDR.","type":"string","layer":"standard","required":true}]}`)

	reg := NewRegistry()
	if err := LoadDir(reg, root); err != nil {
		t.Fatal(err)
	}
	mod, _ := reg.Lookup("recon/scoped")
	res := Run(context.Background(), mod, Config{Options: map[string]string{"TARGET": "192.0.2.1", "SCOPE": "127.0.0.0/8"}}, io.Discard, io.Discard)
	if res.Status != ExecFailed || !strings.Contains(res.Err.Error(), "outside declared SCOPE") {
		t.Fatalf("result = %#v", res)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("tool ran despite out-of-scope target")
	}
}

func TestManifestHTTP(t *testing.T) {
	root := t.TempDir()
	modDir := filepath.Join(root, "web-app", "api-check")
	raw, _ := json.Marshal(map[string]any{
		"id": "web-app/api-check", "name": "API Check", "category": "web-app", "description": "HTTP test.",
		"kind": "http", "url": "https://example.com/search", "method": "POST",
		"query":   map[string]string{"q": "{QUERY}"},
		"headers": map[string]string{"Authorization": "Bearer {TOKEN}"},
		"body":    map[string]any{"search": "{QUERY}"},
		"options": []map[string]any{
			{"name": "QUERY", "description": "Query.", "type": "string", "layer": "standard", "required": true},
			{"name": "TOKEN", "description": "Token.", "type": "string", "layer": "advanced", "required": true, "sensitive": true},
		},
	})
	writeManifest(t, modDir, string(raw))
	reg := NewRegistry()
	if err := LoadDir(reg, root); err != nil {
		t.Fatal(err)
	}
	mod, _ := reg.Lookup("web-app/api-check")
	exec := mod.Executor.(HTTPExecutor)
	exec.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		u, err := url.Parse(r.URL.String())
		data, _ := io.ReadAll(r.Body)
		var body map[string]string
		_ = json.Unmarshal(data, &body)
		if err != nil || u.Query().Get("q") != "two words" || r.Header.Get("Authorization") != "Bearer tok-123" || body["search"] != "two words" {
			t.Errorf("unexpected request: url=%q auth=%q body=%v", r.URL, r.Header.Get("Authorization"), body)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok")), Request: r}, nil
	})}
	mod.Executor = exec
	var out bytes.Buffer
	res := Run(context.Background(), mod, Config{Options: map[string]string{"QUERY": "two words", "TOKEN": "tok-123"}}, &out, io.Discard)
	if res.Status != ExecCompleted || out.String() != "ok" {
		t.Fatalf("result=%#v out=%q", res, out.String())
	}
}

func TestCommandTimeoutAndCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test script requires Unix shell")
	}
	root := t.TempDir()
	modDir := filepath.Join(root, "recon", "proc")
	if err := os.MkdirAll(modDir, 0700); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(modDir, "tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nexit 7\n"), 0700); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, modDir, `{"id":"recon/proc","name":"Proc","category":"recon","description":"Proc test.","kind":"command","executable":"./tool"}`)
	reg := NewRegistry()
	if err := LoadDir(reg, root); err != nil {
		t.Fatal(err)
	}
	mod, _ := reg.Lookup("recon/proc")
	failed := Run(context.Background(), mod, Config{}, io.Discard, io.Discard)
	if failed.Status != ExecFailed || failed.Output.ExitCode == nil || *failed.Output.ExitCode != 7 {
		t.Fatalf("failed result = %#v", failed)
	}

	if err := os.WriteFile(tool, []byte("#!/bin/sh\nexec /bin/sleep 5\n"), 0700); err != nil {
		t.Fatal(err)
	}
	mod.Executor = CommandExecutor{Manifest: Manifest{Executable: "./tool", Directory: modDir, TimeoutSeconds: 1}}
	timedOut := Run(context.Background(), mod, Config{}, io.Discard, io.Discard)
	if timedOut.Status != ExecFailed || timedOut.Err == nil || !strings.Contains(timedOut.Err.Error(), "timed out") {
		t.Fatalf("timeout result = %#v", timedOut)
	}

	marker := filepath.Join(t.TempDir(), "started")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\ntouch "+marker+"\nexec /bin/sleep 5\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Result, 1)
	go func() { done <- Run(ctx, mod, Config{}, io.Discard, io.Discard) }()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
	}
	cancel()
	select {
	case res := <-done:
		if res.Status != ExecCancelled {
			t.Fatalf("cancelled result = %#v", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled process did not stop")
	}
}
