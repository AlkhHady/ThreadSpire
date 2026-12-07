package module

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Status string

const (
	ExecPending   Status = "pending"
	ExecRunning   Status = "running"
	ExecCompleted Status = "completed"
	ExecFailed    Status = "failed"
	ExecCancelled Status = "cancelled"

	httpBodyLimit = 256 << 10
)

type Executor interface {
	Execute(context.Context, Config, io.Writer, io.Writer) error
}

type Output struct {
	ProcessID      int
	ExitCode       *int
	Summary        string
	StructuredData json.RawMessage
	RawArtifact    []byte
	ArtifactName   string
	ArtifactType   string
}

type OutputExecutor interface {
	ExecuteWithOutput(context.Context, Config, io.Writer, io.Writer) (Output, error)
}

type ConfigValidator interface {
	ValidateConfig(Config) error
}

type Result struct {
	Status Status
	Err    error
	Output Output
}

func Run(ctx context.Context, m Module, cfg Config, stdout, stderr io.Writer) Result {
	res := Result{Status: ExecPending}
	state := &OptionState{Values: make(map[string]string, len(cfg.Options)), Arguments: append([]string(nil), cfg.Arguments...)}
	for k, v := range cfg.Options {
		state.Values[strings.ToUpper(k)] = v
	}
	if problems := ValidateState(m, state); len(problems) != 0 {
		res.Status = ExecFailed
		res.Err = fmt.Errorf("validation failed: %s", strings.Join(problems, "; "))
		return res
	}
	prepared := PrepareConfig(m, state)
	if ctx.Err() != nil {
		res.Status = ExecCancelled
		return res
	}
	if m.Executor == nil {
		res.Status = ExecFailed
		res.Err = fmt.Errorf("module %q has no executor", m.ID)
		return res
	}
	res.Status = ExecRunning
	if execOut, ok := m.Executor.(OutputExecutor); ok {
		res.Output, res.Err = execOut.ExecuteWithOutput(ctx, prepared, stdout, stderr)
	} else {
		res.Err = m.Executor.Execute(ctx, prepared, stdout, stderr)
	}
	if ctx.Err() != nil {
		res.Status = ExecCancelled
		res.Err = nil
	} else if res.Err != nil {
		res.Status = ExecFailed
	} else {
		res.Status = ExecCompleted
	}
	return res
}

type CommandExecutor struct {
	Manifest Manifest
}

func (e CommandExecutor) ValidateConfig(cfg Config) error {
	if !e.Manifest.AppendRawArguments && len(cfg.Arguments) != 0 {
		return fmt.Errorf("raw arguments are disabled for this module")
	}
	return validateManifestConfig(e.Manifest, cfg)
}

func (e CommandExecutor) Execute(ctx context.Context, cfg Config, stdout, stderr io.Writer) error {
	_, err := e.ExecuteWithOutput(ctx, cfg, stdout, stderr)
	return err
}

func (e CommandExecutor) ExecuteWithOutput(ctx context.Context, cfg Config, stdout, stderr io.Writer) (Output, error) {
	if err := e.ValidateConfig(cfg); err != nil {
		return Output{}, err
	}
	timeout, _ := resolveTimeout(e.Manifest, cfg)
	if err := validateExecutablePath(e.Manifest.Directory, e.Manifest.Executable); err != nil {
		return Output{}, err
	}
	exe, err := resolveExecutable(e.Manifest)
	if err != nil {
		return Output{}, err
	}
	args := make([]string, len(e.Manifest.Args), len(e.Manifest.Args)+len(cfg.Arguments))
	for i, arg := range e.Manifest.Args {
		args[i] = renderTemplate(arg, cfg)
	}
	if e.Manifest.AppendRawArguments {
		args = append(args, cfg.Arguments...)
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, exe, args...)
	cmd.Dir = e.Manifest.Directory
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Run()
	out := processOutput(cmd)
	if cmdCtx.Err() != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, fmt.Errorf("module process timed out after %s", timeout)
	}
	if err != nil {
		return out, fmt.Errorf("module process failed: %w", err)
	}
	out.Summary = "Module process completed successfully."
	return out, nil
}

type HTTPExecutor struct {
	Manifest Manifest
	Client   *http.Client
}

func (e HTTPExecutor) ValidateConfig(cfg Config) error {
	if len(cfg.Arguments) != 0 {
		return fmt.Errorf("raw arguments are not supported for HTTP modules")
	}
	return validateManifestConfig(e.Manifest, cfg)
}

func (e HTTPExecutor) Execute(ctx context.Context, cfg Config, stdout, stderr io.Writer) error {
	_, err := e.ExecuteWithOutput(ctx, cfg, stdout, stderr)
	return err
}

func (e HTTPExecutor) ExecuteWithOutput(ctx context.Context, cfg Config, stdout, _ io.Writer) (Output, error) {
	if err := e.ValidateConfig(cfg); err != nil {
		return Output{}, err
	}
	timeout, _ := resolveTimeout(e.Manifest, cfg)
	endpoint, err := url.Parse(e.Manifest.URL)
	if err != nil {
		return Output{}, fmt.Errorf("invalid API URL: %w", err)
	}
	query := endpoint.Query()
	for k, v := range e.Manifest.Query {
		query.Set(k, renderTemplate(v, cfg))
	}
	endpoint.RawQuery = query.Encode()

	var body io.Reader
	if len(e.Manifest.Body) != 0 {
		var value any
		dec := json.NewDecoder(bytes.NewReader(e.Manifest.Body))
		dec.UseNumber()
		if err := dec.Decode(&value); err != nil {
			return Output{}, fmt.Errorf("decode API body: %w", err)
		}
		encoded, err := json.Marshal(renderJSONTemplates(value, cfg))
		if err != nil {
			return Output{}, fmt.Errorf("encode API body: %w", err)
		}
		body = bytes.NewReader(encoded)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, e.Manifest.Method, endpoint.String(), body)
	if err != nil {
		return Output{}, fmt.Errorf("build API request: %w", err)
	}
	for k, v := range e.Manifest.Headers {
		req.Header.Set(k, renderTemplate(v, cfg))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := e.Client
	if client == nil {
		client = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 || r.URL.Scheme != endpoint.Scheme || r.URL.Host != endpoint.Host {
				return http.ErrUseLastResponse
			}
			return nil
		}}
	}
	resp, err := client.Do(req)
	if err != nil {
		if reqCtx.Err() != nil {
			if ctx.Err() != nil {
				return Output{}, ctx.Err()
			}
			return Output{}, fmt.Errorf("API request timed out after %s", timeout)
		}
		return Output{}, fmt.Errorf("API request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, httpBodyLimit+1))
	if err != nil {
		return Output{}, fmt.Errorf("read API response: %w", err)
	}
	out := Output{Summary: fmt.Sprintf("API returned HTTP %d.", resp.StatusCode)}
	if len(data) > httpBodyLimit {
		data = data[:httpBodyLimit]
		_, _ = stdout.Write(data)
		return out, fmt.Errorf("API response exceeds %d KiB", httpBodyLimit/1024)
	}
	if _, err := stdout.Write(data); err != nil {
		return out, fmt.Errorf("write API response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, fmt.Errorf("API returned HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return out, nil
}

func resolveExecutable(m Manifest) (string, error) {
	if filepath.IsAbs(m.Executable) {
		return m.Executable, nil
	}
	if strings.ContainsAny(m.Executable, `/\`) {
		return filepath.Abs(filepath.Join(m.Directory, filepath.Clean(m.Executable)))
	}
	path, err := exec.LookPath(m.Executable)
	if err != nil {
		return "", fmt.Errorf("executable %q not found on PATH", m.Executable)
	}
	return path, nil
}

func resolveTimeout(m Manifest, cfg Config) (time.Duration, error) {
	seconds := m.TimeoutSeconds
	if val, ok := optionFold(cfg.Options, "TIMEOUT"); ok && val != "" {
		parsed, err := strconv.Atoi(val)
		if err != nil || parsed < 1 || parsed > 3600 {
			return 0, fmt.Errorf("TIMEOUT must be between 1 and 3600 seconds")
		}
		seconds = parsed
	}
	return time.Duration(seconds) * time.Second, nil
}

func validateManifestConfig(m Manifest, cfg Config) error {
	if _, err := resolveTimeout(m, cfg); err != nil {
		return err
	}
	if m.Scope == nil {
		return nil
	}
	targetText, _ := optionFold(cfg.Options, m.Scope.TargetOption)
	target, err := netip.ParseAddr(strings.TrimSpace(targetText))
	if err != nil || target.Zone() != "" {
		return fmt.Errorf("%s must be one IP address", m.Scope.TargetOption)
	}
	cidrText, _ := optionFold(cfg.Options, m.Scope.CIDROption)
	cidr, err := netip.ParsePrefix(strings.TrimSpace(cidrText))
	if err != nil {
		return fmt.Errorf("%s must be a valid CIDR", m.Scope.CIDROption)
	}
	if !cidr.Contains(target) {
		return fmt.Errorf("%s is outside declared %s", m.Scope.TargetOption, m.Scope.CIDROption)
	}
	return nil
}

func processOutput(cmd *exec.Cmd) Output {
	var out Output
	if cmd.Process != nil {
		out.ProcessID = cmd.Process.Pid
	}
	if cmd.ProcessState != nil {
		code := cmd.ProcessState.ExitCode()
		out.ExitCode = &code
	}
	return out
}

func renderTemplate(value string, cfg Config) string {
	var b strings.Builder
	for len(value) > 0 {
		start := strings.IndexByte(value, '{')
		if start < 0 {
			b.WriteString(value)
			break
		}
		b.WriteString(value[:start])
		end := strings.IndexByte(value[start+1:], '}')
		if end < 0 {
			b.WriteString(value[start:])
			break
		}
		name := value[start+1 : start+1+end]
		if val, ok := optionFold(cfg.Options, name); ok {
			b.WriteString(val)
		} else {
			b.WriteString(value[start : start+end+2])
		}
		value = value[start+end+2:]
	}
	return b.String()
}

func optionFold(options map[string]string, name string) (string, bool) {
	for opt, val := range options {
		if strings.EqualFold(opt, name) {
			return val, true
		}
	}
	return "", false
}

func renderJSONTemplates(value any, cfg Config) any {
	switch v := value.(type) {
	case string:
		return renderTemplate(v, cfg)
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = renderJSONTemplates(child, cfg)
		}
		return out
	case map[string]any:
		out := maps.Clone(v)
		for k, child := range out {
			out[k] = renderJSONTemplates(child, cfg)
		}
		return out
	}
	return value
}
