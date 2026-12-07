package module

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	StatusImplemented  = "implemented"
	StatusExperimental = "experimental"
	StatusUnavailable  = "unavailable"

	OptString  = "string"
	OptInteger = "integer"
	OptBoolean = "boolean"
	OptPath    = "path"
	OptEnum    = "enum"
	LayerStd   = "standard"
	LayerAdv   = "advanced"
)

type Category struct {
	ID   string
	Name string
	Slug string
}

type Option struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Layer       string   `json:"layer"`
	Default     string   `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Values      []string `json:"values,omitempty"`
	Min         *int     `json:"min,omitempty"`
	Max         *int     `json:"max,omitempty"`
	Conflicts   []string `json:"conflicts,omitempty"`
	Sensitive   bool     `json:"sensitive,omitempty"`
}

type Module struct {
	ID          string
	Name        string
	Category    string
	Description string
	Status      string
	Options     []Option
	Executor    Executor
}

type Config struct {
	Options   map[string]string
	Arguments []string
}

type OptionState struct {
	Values    map[string]string
	Arguments []string
}

func NewOptionState() *OptionState {
	return &OptionState{Values: make(map[string]string)}
}

type Registry struct {
	categories []Category
	modules    map[string]Module
	configs    map[string]*OptionState
	selected   string
}

func NewRegistry() *Registry {
	return &Registry{
		categories: []Category{
			{ID: "01", Name: "Recon", Slug: "recon"},
			{ID: "02", Name: "Enumeration", Slug: "enumeration"},
			{ID: "03", Name: "Vulnerability Analysis", Slug: "vulnerability-analysis"},
			{ID: "04", Name: "Web App", Slug: "web-app"},
			{ID: "05", Name: "Exploitation", Slug: "exploitation"},
			{ID: "06", Name: "Password Attacks", Slug: "password-attacks"},
			{ID: "07", Name: "PrivEsc", Slug: "privesc"},
			{ID: "08", Name: "Active Directory", Slug: "active-directory"},
			{ID: "09", Name: "Pivoting-Lateral Movement", Slug: "pivoting-lateral-movement"},
			{ID: "10", Name: "Reporting-Templates", Slug: "reporting-templates"},
			{ID: "11", Name: "Shells", Slug: "shells"},
			{ID: "12", Name: "CMD-PowerShell", Slug: "cmd-powershell"},
			{ID: "13", Name: "Network Analysis", Slug: "network-analysis"},
			{ID: "14", Name: "Cryptography", Slug: "cryptography"},
			{ID: "15", Name: "Social Engineering", Slug: "social-engineering"},
		},
		modules: make(map[string]Module),
		configs: make(map[string]*OptionState),
	}
}

func (r *Registry) Categories() []Category {
	return slices.Clone(r.categories)
}

func (r *Registry) Category(slug string) (Category, bool) {
	for _, cat := range r.categories {
		if cat.Slug == slug {
			return cat, true
		}
	}
	return Category{}, false
}

func (r *Registry) Register(m Module) error {
	if _, exists := r.modules[m.ID]; exists {
		return fmt.Errorf("module %q is already registered", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.Description) == "" {
		return fmt.Errorf("module name and description are required")
	}
	if m.Status != StatusImplemented && m.Status != StatusExperimental && m.Status != StatusUnavailable {
		return fmt.Errorf("module %q has invalid status %q", m.ID, m.Status)
	}
	cat, ok := r.Category(m.Category)
	if !ok {
		return fmt.Errorf("unknown module category %q", m.Category)
	}
	parts := strings.Split(m.ID, "/")
	if len(parts) != 2 || parts[0] != cat.Slug || !ValidIdentifier(parts[1]) {
		return fmt.Errorf("module ID must use %s/<submodule>", cat.Slug)
	}
	if !ValidIdentifier(parts[0]) {
		return fmt.Errorf("invalid module ID %q", m.ID)
	}
	if err := ValidateOptions(m.Options); err != nil {
		return fmt.Errorf("module %q options: %w", m.ID, err)
	}
	m.Options = CloneOptions(m.Options)
	r.modules[m.ID] = m
	r.configs[m.ID] = NewOptionState()
	return nil
}

func (r *Registry) Lookup(id string) (Module, bool) {
	m, ok := r.modules[id]
	if ok {
		m.Options = CloneOptions(m.Options)
	}
	return m, ok
}

func (r *Registry) List() []Module {
	out := make([]Module, 0, len(r.modules))
	for _, m := range r.modules {
		out = append(out, Clone(m))
	}
	slices.SortFunc(out, func(a, b Module) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (r *Registry) Search(query string) []Module {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil
	}
	var matches []Module
	for _, m := range r.modules {
		cat, _ := r.Category(m.Category)
		for _, field := range []string{m.ID, m.Name, m.Category, cat.ID, cat.Name} {
			if strings.Contains(strings.ToLower(field), query) {
				matches = append(matches, Clone(m))
				break
			}
		}
	}
	slices.SortFunc(matches, func(a, b Module) int { return strings.Compare(a.ID, b.ID) })
	return matches
}

func (r *Registry) Select(id string) error {
	m, ok := r.Lookup(id)
	if !ok {
		return fmt.Errorf("module %q is not registered", id)
	}
	if m.Status != StatusImplemented {
		return fmt.Errorf("module %q is %s and cannot be selected", id, m.Status)
	}
	r.selected = id
	return nil
}

func (r *Registry) Deselect() {
	r.selected = ""
}

func (r *Registry) Selected() (Module, bool) {
	return r.Lookup(r.selected)
}

func (r *Registry) SelectedConfig() (Module, *OptionState, bool) {
	m, ok := r.Selected()
	if !ok {
		return Module{}, nil, false
	}
	return m, r.configs[m.ID], true
}

func ValidIdentifier(value string) bool {
	if value == "" || strings.Contains(value, "/") || strings.ToLower(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func CloneOptions(options []Option) []Option {
	cloned := slices.Clone(options)
	for i := range cloned {
		cloned[i].Values = slices.Clone(cloned[i].Values)
		cloned[i].Conflicts = slices.Clone(cloned[i].Conflicts)
		if cloned[i].Min != nil {
			v := *cloned[i].Min
			cloned[i].Min = &v
		}
		if cloned[i].Max != nil {
			v := *cloned[i].Max
			cloned[i].Max = &v
		}
	}
	return cloned
}

func Clone(m Module) Module {
	m.Options = CloneOptions(m.Options)
	return m
}

func CloneConfig(cfg Config) Config {
	return Config{
		Options:   maps.Clone(cfg.Options),
		Arguments: slices.Clone(cfg.Arguments),
	}
}

func NormalizeConfig(m Module, cfg Config) Config {
	in := CloneConfig(cfg)
	out := Config{
		Options:   make(map[string]string, len(m.Options)+len(in.Options)),
		Arguments: in.Arguments,
	}
	known := make(map[string]bool, len(in.Options))
	for _, opt := range m.Options {
		val := opt.Default
		for name, configured := range in.Options {
			if strings.EqualFold(name, opt.Name) {
				val = configured
				known[name] = true
			}
		}
		out.Options[opt.Name] = val
	}
	for name, val := range in.Options {
		if !known[name] {
			out.Options[name] = val
		}
	}
	return out
}

func ValidateOptions(options []Option) error {
	byName := make(map[string]Option, len(options))
	for _, opt := range options {
		name := strings.ToUpper(opt.Name)
		if name == "" || strings.TrimSpace(opt.Name) != opt.Name || opt.Description == "" {
			return fmt.Errorf("option names and descriptions are required")
		}
		if _, exists := byName[name]; exists {
			return fmt.Errorf("duplicate option %q", opt.Name)
		}
		if opt.Layer != LayerStd && opt.Layer != LayerAdv {
			return fmt.Errorf("option %s has invalid layer %q", name, opt.Layer)
		}
		if opt.Min != nil && opt.Max != nil && *opt.Min > *opt.Max {
			return fmt.Errorf("option %s has minimum greater than maximum", name)
		}
		if (opt.Min != nil || opt.Max != nil) && opt.Type != OptInteger {
			return fmt.Errorf("option %s uses numeric bounds with non-integer type", name)
		}
		if opt.Type == OptEnum && len(opt.Values) == 0 {
			return fmt.Errorf("enum option %s requires allowed values", name)
		}
		if opt.Type != OptEnum && len(opt.Values) != 0 {
			return fmt.Errorf("option %s only supports allowed values for enum type", name)
		}
		switch opt.Type {
		case OptString, OptInteger, OptBoolean, OptPath, OptEnum:
		default:
			return fmt.Errorf("option %s has invalid type %q", name, opt.Type)
		}
		if opt.Default != "" {
			if err := ValidateValue(opt, opt.Default); err != nil {
				return fmt.Errorf("option %s default: %w", name, err)
			}
		}
		byName[name] = opt
	}
	for name, opt := range byName {
		for _, conflict := range opt.Conflicts {
			if _, exists := byName[strings.ToUpper(conflict)]; !exists {
				return fmt.Errorf("option %s conflicts with unknown option %q", name, conflict)
			}
		}
	}
	return nil
}

func ValidateValue(opt Option, value string) error {
	if strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("must not contain NUL")
	}
	switch opt.Type {
	case OptString:
	case OptInteger:
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("must be an integer")
		}
		if opt.Min != nil && n < *opt.Min {
			return fmt.Errorf("must be at least %d", *opt.Min)
		}
		if opt.Max != nil && n > *opt.Max {
			return fmt.Errorf("must be at most %d", *opt.Max)
		}
	case OptBoolean:
		if _, err := strconv.ParseBool(value); err != nil {
			return fmt.Errorf("must be true or false")
		}
	case OptPath:
		if value == "" {
			return fmt.Errorf("must not be empty")
		}
	case OptEnum:
		if !slices.Contains(opt.Values, value) {
			return fmt.Errorf("must be one of: %s", strings.Join(opt.Values, ", "))
		}
	}
	return nil
}

func FindOption(m Module, name string) (Option, bool) {
	for _, opt := range m.Options {
		if strings.EqualFold(opt.Name, name) {
			return opt, true
		}
	}
	return Option{}, false
}

func ValidateState(m Module, state *OptionState) []string {
	var problems []string
	for name := range state.Values {
		if _, ok := FindOption(m, name); !ok {
			problems = append(problems, fmt.Sprintf("unknown option %s", name))
		}
	}
	for _, opt := range m.Options {
		val := OptionValue(opt, state)
		if opt.Required && strings.TrimSpace(val) == "" {
			problems = append(problems, fmt.Sprintf("%s is required", opt.Name))
			continue
		}
		if val != "" {
			if err := ValidateValue(opt, val); err != nil {
				problems = append(problems, fmt.Sprintf("%s %s", opt.Name, err))
			}
		}
		if !optionEnabled(opt, val) {
			continue
		}
		for _, conflict := range opt.Conflicts {
			other, _ := FindOption(m, conflict)
			if optionEnabled(other, OptionValue(other, state)) {
				problems = append(problems, fmt.Sprintf("%s conflicts with %s", opt.Name, other.Name))
			}
		}
	}
	for _, arg := range state.Arguments {
		if strings.ContainsRune(arg, '\x00') {
			problems = append(problems, "raw argument contains NUL")
		}
	}
	if validator, ok := m.Executor.(ConfigValidator); ok && len(problems) == 0 {
		if err := validator.ValidateConfig(PrepareConfig(m, state)); err != nil {
			problems = append(problems, err.Error())
		}
	}
	return problems
}

func OptionValue(opt Option, state *OptionState) string {
	if val, set := state.Values[strings.ToUpper(opt.Name)]; set {
		return val
	}
	return opt.Default
}

func PrepareConfig(m Module, state *OptionState) Config {
	opts := make(map[string]string, len(m.Options))
	for _, opt := range m.Options {
		opts[opt.Name] = OptionValue(opt, state)
	}
	return Config{Options: opts, Arguments: slices.Clone(state.Arguments)}
}

func SensitiveValues(m Module, cfg Config) []string {
	var secrets []string
	for _, opt := range m.Options {
		if !opt.Sensitive {
			continue
		}
		for name, val := range cfg.Options {
			if strings.EqualFold(name, opt.Name) && val != "" {
				secrets = append(secrets, val)
			}
		}
	}
	return secrets
}

func optionEnabled(opt Option, value string) bool {
	if value == "" {
		return false
	}
	if opt.Type == OptBoolean {
		enabled, _ := strconv.ParseBool(value)
		return enabled
	}
	return true
}
