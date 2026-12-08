package console

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"threadspire/internal/module"
	"threadspire/internal/session"
	"threadspire/internal/storage"
	"threadspire/internal/visualization"
)

//go:embed help.txt
var helpText string

type commandHandler func([]string) error

type Console struct {
	in         io.Reader
	out        io.Writer
	errOut     io.Writer
	done       bool
	handlers   map[string]commandHandler
	native     func(context.Context, string) error
	registry   *module.Registry
	sessions   *session.Manager
	storage    *storage.Store
	viewerURL  string
	viewerStop func() error
	events     *visualization.Hub
}

func newConsole(in io.Reader, out, errOut io.Writer, store *storage.Store) *Console {
	if in == nil {
		in = os.Stdin
	}
	events := visualization.NewHub()
	sessions := session.NewManager(store)
	sessions.SetEventHub(events)
	c := &Console{
		in:       in,
		out:      out,
		errOut:   errOut,
		registry: module.NewRegistry(),
		sessions: sessions,
		storage:  store,
		events:   events,
	}
	c.handlers = map[string]commandHandler{
		"help":             c.help,
		"viewer":           c.openViewer,
		"version":          c.version,
		"clear":            c.clear,
		"exit":             c.exit,
		"status":           c.status,
		"config":           c.config,
		"catalog":          c.catalog,
		"search":           c.search,
		"inspect":          c.inspect,
		"select":           c.selectModule,
		"deselect":         c.deselectModule,
		"categories":       c.categories,
		"configure":        c.configure,
		"set":              c.setOption,
		"unset":            c.unsetOption,
		"reset":            c.resetOptions,
		"arguments":        c.arguments,
		"validate":         c.validateOptions,
		"execute":          c.executeModule,
		"sessions":         c.listSessions,
		"session info":     c.sessionInfo,
		"session logs":     c.sessionLogs,
		"session stop":     c.stopSession,
		"activity":         c.activity,
		"results":          c.listResults,
		"result inspect":   c.inspectResult,
		"artifacts":        c.listArtifacts,
		"artifact inspect": c.inspectArtifact,
		"export":           c.export,
	}
	c.native = func(ctx context.Context, input string) error {
		return executeNative(ctx, input, c.in, out, errOut)
	}
	return c
}

func (c *Console) execute(input string) error {
	args, err := parseInput(input)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return nil
	}
	for end := len(args); end > 0; end-- {
		if handler, ok := c.handlers[strings.Join(args[:end], " ")]; ok {
			return handler(args[end:])
		}
	}
	if args[0] == "cd" {
		return c.changeDirectory(args[1:])
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := c.native(ctx, input); ctx.Err() == nil {
		return err
	}
	return nil
}

func (c *Console) help(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("help: takes no arguments")
	}
	_, err := fmt.Fprint(c.out, helpText)
	return err
}

func (c *Console) version(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("version: takes no arguments")
	}
	_, err := fmt.Fprintf(c.out, "ThreadSpire v%s\n", version)
	return err
}

func (c *Console) clear(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("clear: takes no arguments")
	}
	_, err := fmt.Fprint(c.out, "\x1b[H\x1b[2J")
	return err
}

func (c *Console) exit(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("exit: takes no arguments")
	}
	c.done = true
	return nil
}

func (c *Console) status(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("status: takes no arguments")
	}
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("status: %w", err)
	}
	selected := "none"
	if mod, ok := c.registry.Selected(); ok {
		selected = mod.ID
	}
	_, err = fmt.Fprintf(c.out, "Console: ready\nWorking directory: %s\nSelected module: %s\n", wd, selected)
	return err
}

func (c *Console) config(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("config: takes no arguments")
	}
	_, err := fmt.Fprintln(c.out, "Framework configuration is not available yet.")
	return err
}

func (c *Console) changeDirectory(args []string) error {
	var path string
	switch len(args) {
	case 0:
		var err error
		path, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("cd: %w", err)
		}
	case 1:
		path = args[0]
	default:
		return fmt.Errorf("cd: expected one path")
	}
	if path == "" {
		return fmt.Errorf("cd: path is empty")
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("cd: %w", err)
		}
		if path == "~" {
			path = home
		} else {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	if err := os.Chdir(path); err != nil {
		return fmt.Errorf("cd: %w", err)
	}
	return nil
}

func (c *Console) catalog(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("catalog: takes no arguments")
	}
	return c.writeModules(c.registry.List())
}

func (c *Console) search(args []string) error {
	query := strings.TrimSpace(strings.Join(args, " "))
	if query == "" {
		return fmt.Errorf("search: enter a name, ID, or category")
	}
	matches := c.registry.Search(query)
	if len(matches) == 0 {
		_, err := fmt.Fprintf(c.out, "No modules match %q.\n", query)
		return err
	}
	return c.writeModules(matches)
}

func (c *Console) inspect(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("inspect: expected one module ID")
	}
	mod, ok := c.registry.Lookup(args[0])
	if !ok {
		return fmt.Errorf("module %q is not registered", args[0])
	}
	cat, _ := c.registry.Category(mod.Category)
	_, err := fmt.Fprintf(c.out, "ID: %s\nName: %s\nCategory: %s - %s\nDescription: %s\nStatus: %s\n", mod.ID, mod.Name, cat.ID, cat.Name, mod.Description, mod.Status)
	return err
}

func (c *Console) selectModule(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("select: expected one module ID")
	}
	if err := c.registry.Select(args[0]); err != nil {
		return err
	}
	_, err := fmt.Fprintf(c.out, "Selected module %s.\n", args[0])
	return err
}

func (c *Console) deselectModule(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("deselect: takes no arguments")
	}
	mod, ok := c.registry.Selected()
	c.registry.Deselect()
	if !ok {
		_, err := fmt.Fprintln(c.out, "No module is selected.")
		return err
	}
	_, err := fmt.Fprintf(c.out, "Deselected module %s.\n", mod.ID)
	return err
}

func (c *Console) categories(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("categories: takes no arguments")
	}
	counts := make(map[string]int)
	for _, mod := range c.registry.List() {
		counts[mod.Category]++
	}
	cats := c.registry.Categories()
	rows := make([][]string, len(cats))
	for i, cat := range cats {
		rows[i] = []string{cat.ID, cat.Name, strconv.Itoa(counts[cat.Slug])}
	}
	return writeTable(c.out, []string{"ID", "CATEGORY", "MODULES"}, rows)
}

func (c *Console) writeModules(mods []module.Module) error {
	if len(mods) == 0 {
		_, err := fmt.Fprintln(c.out, "No modules are registered.")
		return err
	}
	rows := make([][]string, len(mods))
	for i, mod := range mods {
		cat, _ := c.registry.Category(mod.Category)
		rows[i] = []string{mod.ID, mod.Name, cat.Name, mod.Status}
	}
	return writeTable(c.out, []string{"ID", "NAME", "CATEGORY", "STATUS"}, rows)
}

func (c *Console) selectedConfig(cmd string) (module.Module, *module.OptionState, error) {
	mod, state, ok := c.registry.SelectedConfig()
	if !ok {
		return module.Module{}, nil, fmt.Errorf("%s: no module is selected", cmd)
	}
	return mod, state, nil
}

func (c *Console) configure(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("configure: takes no arguments")
	}
	mod, state, err := c.selectedConfig("configure")
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(c.out, "Module: %s\n", mod.ID); err != nil {
		return err
	}
	for _, layer := range []struct{ key, title string }{
		{module.LayerStd, "Standard"},
		{module.LayerAdv, "Advanced"},
	} {
		if _, err := fmt.Fprintf(c.out, "%s options\n", layer.title); err != nil {
			return err
		}
		var rows [][]string
		for _, opt := range mod.Options {
			if opt.Layer != layer.key {
				continue
			}
			val := module.OptionValue(opt, state)
			if opt.Sensitive && val != "" {
				val = "[redacted]"
			}
			req := "no"
			if opt.Required {
				req = "yes"
			}
			rows = append(rows, []string{opt.Name, opt.Type, req, val, opt.Description})
		}
		if err := writeTable(c.out, []string{"NAME", "TYPE", "REQUIRED", "VALUE", "DESCRIPTION"}, rows); err != nil {
			return err
		}
	}
	return nil
}

func (c *Console) setOption(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("set: expected an option name and value")
	}
	mod, state, err := c.selectedConfig("set")
	if err != nil {
		return err
	}
	opt, ok := module.FindOption(mod, args[0])
	if !ok {
		return fmt.Errorf("set: unknown option %q", args[0])
	}
	if err := module.ValidateValue(opt, args[1]); err != nil {
		return fmt.Errorf("set: %s: %w", opt.Name, err)
	}
	state.Values[strings.ToUpper(opt.Name)] = args[1]
	_, err = fmt.Fprintf(c.out, "Set %s.\n", opt.Name)
	return err
}

func (c *Console) unsetOption(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("unset: expected one option name")
	}
	mod, state, err := c.selectedConfig("unset")
	if err != nil {
		return err
	}
	opt, ok := module.FindOption(mod, args[0])
	if !ok {
		return fmt.Errorf("unset: unknown option %q", args[0])
	}
	delete(state.Values, strings.ToUpper(opt.Name))
	_, err = fmt.Fprintf(c.out, "Unset %s.\n", opt.Name)
	return err
}

func (c *Console) resetOptions(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("reset: takes no arguments")
	}
	_, state, err := c.selectedConfig("reset")
	if err != nil {
		return err
	}
	state.Values = make(map[string]string)
	state.Arguments = nil
	_, err = fmt.Fprintln(c.out, "Module options reset to defaults.")
	return err
}

func (c *Console) arguments(args []string) error {
	_, state, err := c.selectedConfig("arguments")
	if err != nil {
		return err
	}
	if len(args) != 0 {
		for _, arg := range args {
			if strings.ContainsRune(arg, '\x00') {
				return fmt.Errorf("arguments: argument contains NUL")
			}
		}
		state.Arguments = append([]string(nil), args...)
		_, err = fmt.Fprintln(c.out, "Raw arguments updated.")
		return err
	}
	if len(state.Arguments) == 0 {
		_, err := fmt.Fprintln(c.out, "No raw arguments are set.")
		return err
	}
	quoted := make([]string, len(state.Arguments))
	for i, arg := range state.Arguments {
		quoted[i] = strconv.Quote(arg)
	}
	_, err = fmt.Fprintln(c.out, strings.Join(quoted, " "))
	return err
}

func (c *Console) validateOptions(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("validate: takes no arguments")
	}
	mod, state, err := c.selectedConfig("validate")
	if err != nil {
		return err
	}
	if probs := module.ValidateState(mod, state); len(probs) > 0 {
		return fmt.Errorf("validate: %s", strings.Join(probs, "; "))
	}
	_, err = fmt.Fprintln(c.out, "Module options are valid.")
	return err
}

func (c *Console) executeModule(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("execute: takes no arguments")
	}
	mod, state, err := c.selectedConfig("execute")
	if err != nil {
		return err
	}
	s, err := c.sessions.Start(mod, module.PrepareConfig(mod, state))
	if err != nil {
		return fmt.Errorf("execute: %w", err)
	}
	_, err = fmt.Fprintf(c.out, "Started session %s (%s).\n", s.ID, mod.ID)
	return err
}

func (c *Console) listSessions(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("sessions: takes no arguments")
	}
	sessions := c.sessions.List()
	if len(sessions) == 0 {
		_, err := fmt.Fprintln(c.out, "No sessions.")
		return err
	}
	rows := make([][]string, len(sessions))
	for i, s := range sessions {
		rows[i] = []string{s.ID, s.ModuleID, string(s.Status), s.StartTime.Format("15:04:05")}
	}
	return writeTable(c.out, []string{"ID", "MODULE", "STATUS", "STARTED"}, rows)
}

func (c *Console) sessionInfo(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("session info: expected one session ID")
	}
	s, ok := c.sessions.Get(args[0])
	if !ok {
		return fmt.Errorf("session %q not found", args[0])
	}
	if _, err := fmt.Fprintf(c.out, "ID: %s\nModule: %s\nStatus: %s\nStarted: %s\n", s.ID, s.ModuleID, s.Status, s.StartTime.Format(time.RFC3339)); err != nil {
		return err
	}
	if !s.EndTime.IsZero() {
		if _, err := fmt.Fprintf(c.out, "Ended: %s\n", s.EndTime.Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if s.ProcessID != 0 {
		if _, err := fmt.Fprintf(c.out, "Process ID: %d\n", s.ProcessID); err != nil {
			return err
		}
	}
	if s.ExitCode != nil {
		if _, err := fmt.Fprintf(c.out, "Exit code: %d\n", *s.ExitCode); err != nil {
			return err
		}
	}
	if s.ResultID != "" {
		if _, err := fmt.Fprintf(c.out, "Result: %s\n", s.ResultID); err != nil {
			return err
		}
	}
	if s.Summary != "" {
		if _, err := fmt.Fprintf(c.out, "Summary: %s\n", s.Summary); err != nil {
			return err
		}
	}
	if s.Error != "" {
		if _, err := fmt.Fprintf(c.out, "Error: %s\n", s.Error); err != nil {
			return err
		}
	}
	return nil
}

func (c *Console) sessionLogs(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("session logs: expected one session ID")
	}
	logs, err := c.sessions.Logs(args[0])
	if err != nil {
		return err
	}
	if logs == "" {
		_, err = fmt.Fprintln(c.out, "No output captured.")
		return err
	}
	_, err = io.WriteString(c.out, logs)
	return err
}

func (c *Console) stopSession(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("session stop: expected one session ID")
	}
	s, err := c.sessions.Stop(args[0])
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.out, "Session %s is %s.\n", s.ID, s.Status)
	return err
}

func (c *Console) activity(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("activity: takes no arguments")
	}
	counts := c.sessions.Counts()
	_, err := fmt.Fprintf(c.out, "Activity: %d running, %d completed, %d failed, %d cancelled.\n",
		counts[session.StatusRunning], counts[session.StatusCompleted], counts[session.StatusFailed], counts[session.StatusCancelled])
	return err
}

func (c *Console) listResults(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("results: takes no arguments")
	}
	store, err := c.store()
	if err != nil {
		return err
	}
	results, err := store.ListResults()
	if err != nil {
		return err
	}
	if len(results) == 0 {
		_, err := fmt.Fprintln(c.out, "No results.")
		return err
	}
	rows := make([][]string, len(results))
	for i, r := range results {
		rows[i] = []string{r.ID, r.SessionID, r.ModuleID, r.Status, r.Timestamp.Format("15:04:05")}
	}
	return writeTable(c.out, []string{"ID", "SESSION", "MODULE", "STATUS", "TIMESTAMP"}, rows)
}

func (c *Console) inspectResult(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("result inspect: expected one result ID")
	}
	store, err := c.store()
	if err != nil {
		return err
	}
	r, err := store.GetResult(args[0])
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(c.out, "ID: %s\nSession: %s\nModule: %s\nTimestamp: %s\nStatus: %s\nSummary: %s\n",
		r.ID, r.SessionID, r.ModuleID, r.Timestamp.Format(time.RFC3339), r.Status, r.Summary); err != nil {
		return err
	}
	if r.ExitCode != nil {
		if _, err := fmt.Fprintf(c.out, "Exit code: %d\n", *r.ExitCode); err != nil {
			return err
		}
	}
	if r.Error != "" {
		if _, err := fmt.Fprintf(c.out, "Error: %s\n", r.Error); err != nil {
			return err
		}
	}
	for _, loc := range r.ArtifactLocations {
		if _, err := fmt.Fprintf(c.out, "Artifact: %s\n", loc); err != nil {
			return err
		}
	}
	return nil
}

func (c *Console) listArtifacts(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("artifacts: takes no arguments")
	}
	store, err := c.store()
	if err != nil {
		return err
	}
	arts, err := store.ListArtifacts()
	if err != nil {
		return err
	}
	if len(arts) == 0 {
		_, err := fmt.Fprintln(c.out, "No artifacts.")
		return err
	}
	rows := make([][]string, len(arts))
	for i, a := range arts {
		rows[i] = []string{a.ID, a.ResultID, a.SessionID, a.Name, strconv.FormatInt(a.SizeBytes, 10), a.Location}
	}
	return writeTable(c.out, []string{"ID", "RESULT", "SESSION", "NAME", "SIZE", "LOCATION"}, rows)
}

func (c *Console) inspectArtifact(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("artifact inspect: expected one artifact ID")
	}
	store, err := c.store()
	if err != nil {
		return err
	}
	a, err := store.GetArtifact(args[0])
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.out, "ID: %s\nResult: %s\nSession: %s\nModule: %s\nName: %s\nType: %s\nSize: %d bytes\nLocation: %s\n",
		a.ID, a.ResultID, a.SessionID, a.ModuleID, a.Name, a.MediaType, a.SizeBytes, a.Location)
	return err
}

func (c *Console) export(args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("export: expected result|artifact, ID, and destination path")
	}
	if strings.TrimSpace(args[2]) == "" || filepath.Base(args[2]) == "." {
		return fmt.Errorf("export: destination path is invalid")
	}
	store, err := c.store()
	if err != nil {
		return err
	}
	switch args[0] {
	case "result":
		err = store.ExportResult(args[1], args[2])
	case "artifact":
		err = store.ExportArtifact(args[1], args[2])
	default:
		return fmt.Errorf("export: type must be result or artifact")
	}
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	_, err = fmt.Fprintf(c.out, "Exported %s %s to %s.\n", args[0], args[1], args[2])
	return err
}

func (c *Console) store() (*storage.Store, error) {
	if c.storage == nil {
		return nil, fmt.Errorf("result storage is unavailable")
	}
	return c.storage, nil
}

func writeTable(out io.Writer, headers []string, rows [][]string) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, strings.Join(headers, "\t")); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintln(w, strings.Join(row, "\t")); err != nil {
			return err
		}
	}
	return w.Flush()
}
