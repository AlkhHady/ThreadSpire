package module

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Manifest struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Category           string            `json:"category"`
	Description        string            `json:"description"`
	Status             string            `json:"status,omitempty"`
	Kind               string            `json:"kind"`
	Options            []Option          `json:"options,omitempty"`
	Executable         string            `json:"executable,omitempty"`
	Args               []string          `json:"args,omitempty"`
	AppendRawArguments bool              `json:"append_raw_arguments,omitempty"`
	URL                string            `json:"url,omitempty"`
	Method             string            `json:"method,omitempty"`
	Query              map[string]string `json:"query,omitempty"`
	Headers            map[string]string `json:"headers,omitempty"`
	Body               json.RawMessage   `json:"body,omitempty"`
	TimeoutSeconds     int               `json:"timeout_seconds,omitempty"`
	Scope              *Scope            `json:"scope,omitempty"`
	Directory          string            `json:"-"`
}

type Scope struct {
	TargetOption string `json:"target_option"`
	CIDROption   string `json:"cidr_option"`
}

func DefaultDir() string {
	if configured := strings.TrimSpace(os.Getenv("THREADSPIRE_MODULES")); configured != "" {
		return configured
	}
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "modules")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return "modules"
	}
	return filepath.Join(wd, "modules")
}

func LoadDir(registry *Registry, root string) error {
	info, err := os.Stat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load modules from %s: %w", root, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("load modules from %s: module path is not a directory", root)
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || entry.Name() != "module.json" {
			return nil
		}
		m, err := readManifest(root, filepath.Dir(path), path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := registry.Register(m); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("load modules from %s: %w", root, err)
	}
	return nil
}

func readManifest(root, dir, filename string) (Module, error) {
	info, err := os.Lstat(filename)
	if err != nil {
		return Module{}, err
	}
	if !info.Mode().IsRegular() {
		return Module{}, fmt.Errorf("manifest must be a regular file")
	}
	if info.Size() > 1<<20 {
		return Module{}, fmt.Errorf("manifest exceeds 1 MiB")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return Module{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var manifest Manifest
	if err := dec.Decode(&manifest); err != nil {
		return Module{}, fmt.Errorf("decode manifest: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return Module{}, fmt.Errorf("manifest must contain one JSON object")
	}
	if manifest.Status == "" {
		manifest.Status = StatusImplemented
	}
	manifest.Directory = dir
	relDir, err := filepath.Rel(root, dir)
	if err != nil {
		return Module{}, err
	}
	parts := strings.Split(filepath.ToSlash(relDir), "/")
	if len(parts) != 2 || manifest.ID != strings.Join(parts, "/") {
		return Module{}, fmt.Errorf("module directory must match ID category/submodule")
	}
	exec, err := buildExecutor(manifest)
	if err != nil {
		return Module{}, err
	}
	return Module{
		ID:          manifest.ID,
		Name:        manifest.Name,
		Category:    manifest.Category,
		Description: manifest.Description,
		Status:      manifest.Status,
		Options:     manifest.Options,
		Executor:    exec,
	}, nil
}

func buildExecutor(manifest Manifest) (Executor, error) {
	if err := ValidateOptions(manifest.Options); err != nil {
		return nil, fmt.Errorf("options: %w", err)
	}
	if manifest.Scope != nil {
		if manifest.AppendRawArguments {
			return nil, fmt.Errorf("scoped modules cannot enable append_raw_arguments")
		}
		for _, name := range []string{manifest.Scope.TargetOption, manifest.Scope.CIDROption} {
			opt, ok := FindOption(Module{Options: manifest.Options}, name)
			if !ok || opt.Type != OptString || !opt.Required {
				return nil, fmt.Errorf("scope options must reference required string options")
			}
		}
		if strings.EqualFold(manifest.Scope.TargetOption, manifest.Scope.CIDROption) {
			return nil, fmt.Errorf("scope target and CIDR options must be different")
		}
	}
	if manifest.TimeoutSeconds == 0 {
		manifest.TimeoutSeconds = 60
	}
	if manifest.TimeoutSeconds < 1 || manifest.TimeoutSeconds > 3600 {
		return nil, fmt.Errorf("timeout_seconds must be between 1 and 3600")
	}
	switch manifest.Kind {
	case "command":
		if strings.TrimSpace(manifest.Executable) == "" || manifest.URL != "" || manifest.Method != "" || len(manifest.Query) != 0 || len(manifest.Headers) != 0 || len(manifest.Body) != 0 {
			return nil, fmt.Errorf("command module requires executable and cannot define HTTP fields")
		}
		if isShellExecutable(manifest.Executable) {
			return nil, fmt.Errorf("shell executables are not allowed for modules; use a program with argv input")
		}
		if err := validateExecutablePath(manifest.Directory, manifest.Executable); err != nil {
			return nil, err
		}
		for _, arg := range manifest.Args {
			if err := validateTemplate(arg, manifest.Options); err != nil {
				return nil, fmt.Errorf("argument template: %w", err)
			}
		}
		return CommandExecutor{Manifest: manifest}, nil
	case "http":
		if manifest.Executable != "" || len(manifest.Args) != 0 || manifest.AppendRawArguments {
			return nil, fmt.Errorf("HTTP module cannot define executable arguments")
		}
		parsed, err := url.Parse(manifest.URL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
			return nil, fmt.Errorf("url must be an absolute HTTP or HTTPS URL without credentials or fragment")
		}
		if strings.ContainsAny(manifest.URL, "{}") {
			return nil, fmt.Errorf("use query, header, or body fields for option placeholders")
		}
		method := strings.ToUpper(manifest.Method)
		if method == "" {
			method = http.MethodGet
		}
		if method != http.MethodGet && method != http.MethodPost {
			return nil, fmt.Errorf("HTTP method must be GET or POST")
		}
		manifest.Method = method
		if method == http.MethodGet && len(manifest.Body) > 0 {
			return nil, fmt.Errorf("GET module cannot define a body")
		}
		for k, v := range manifest.Query {
			if strings.TrimSpace(k) == "" {
				return nil, fmt.Errorf("query parameter names must not be empty")
			}
			if err := validateTemplate(v, manifest.Options); err != nil {
				return nil, fmt.Errorf("query %s: %w", k, err)
			}
		}
		for k, v := range manifest.Headers {
			if http.CanonicalHeaderKey(k) == "" {
				return nil, fmt.Errorf("invalid HTTP header name %q", k)
			}
			if err := validateTemplate(v, manifest.Options); err != nil {
				return nil, fmt.Errorf("header %s: %w", k, err)
			}
		}
		if len(manifest.Body) > 0 {
			var body any
			if err := json.Unmarshal(manifest.Body, &body); err != nil {
				return nil, fmt.Errorf("body must be valid JSON: %w", err)
			}
			if err := validateJSONTemplates(body, manifest.Options); err != nil {
				return nil, fmt.Errorf("body: %w", err)
			}
		}
		return HTTPExecutor{Manifest: manifest}, nil
	default:
		return nil, fmt.Errorf("kind must be command or http")
	}
}

func isShellExecutable(executable string) bool {
	name := strings.ToLower(strings.TrimSuffix(filepath.Base(executable), ".exe"))
	switch name {
	case "sh", "bash", "dash", "zsh", "ksh", "csh", "tcsh", "fish", "ash", "cmd", "powershell", "pwsh", "busybox":
		return true
	default:
		return false
	}
}

func validateExecutablePath(dir, executable string) error {
	if strings.ContainsRune(executable, '\x00') {
		return fmt.Errorf("executable contains NUL")
	}
	if filepath.IsAbs(executable) || !strings.ContainsAny(executable, `/\`) {
		return nil
	}
	clean := filepath.Clean(executable)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("relative executable must stay inside its module directory")
	}
	candidate := filepath.Join(dir, clean)
	if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
		rel, err := filepath.Rel(dir, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("relative executable symlink must stay inside its module directory")
		}
	}
	return nil
}

func validateTemplate(value string, options []Option) error {
	for len(value) > 0 {
		start := strings.IndexByte(value, '{')
		closeBefore := strings.IndexByte(value, '}')
		if closeBefore >= 0 && (start < 0 || closeBefore < start) {
			return fmt.Errorf("unmatched closing brace")
		}
		if start < 0 {
			return nil
		}
		end := strings.IndexByte(value[start+1:], '}')
		if end < 0 {
			return fmt.Errorf("unfinished option placeholder")
		}
		name := value[start+1 : start+1+end]
		if _, ok := FindOption(Module{Options: options}, name); !ok {
			return fmt.Errorf("unknown option placeholder {%s}", name)
		}
		value = value[start+1+end+1:]
	}
	return nil
}

func validateJSONTemplates(value any, options []Option) error {
	switch v := value.(type) {
	case string:
		return validateTemplate(v, options)
	case []any:
		for _, child := range v {
			if err := validateJSONTemplates(child, options); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, child := range v {
			if err := validateJSONTemplates(child, options); err != nil {
				return err
			}
		}
	}
	return nil
}
