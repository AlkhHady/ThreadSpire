<div align="center">

![ThreadSpire Logo](assets/logo.png)<br>

</div>

# ThreadSpire

ThreadSpire (`tsp`) is a Go CLI console for managing security tool modules, sessions, local output artifacts, and a 3D operations viewer.

## Disclaimer
  
ThreadSpire is intended for authorized security testing and educational use only. Run modules only against systems you own or have explicit permission to test.
You are responsible for complying with applicable laws and for any actions performed by external tools invoked through this console.

**Author:** Alkhalifi Zikri Hady  
**GitHub:** https://github.com/AlkhHady  
**Version:** 1.0.0

## Build and run

```sh
go build -buildvcs=false -o threadspire ./cmd/threadspire
./threadspire
```

If startup output or storage initialization fails, the process exits with a nonzero status.

## 3D workspace

Run `viewer` from the CLI to open the local operations room. The editable Blender scene is `assets/3d/threadspire/ThreadSpire_MainRoom.blend`; the viewer loads `internal/viewer/static/models/ThreadSpire_MainRoom.glb`.

Rebuild the scene and model exports with Blender 5.3 installed on `PATH`:

```sh
blender -b --python scripts/3d/build_threadspire.py
```

## Commands

General:
- `help`: list implemented commands.
- `version`: show the application version.
- `clear`: clear the terminal.
- `exit`: close the console.
- `status`: show console readiness, working directory, and selected module.
- `config`: report framework configuration status (not implemented yet).
- `viewer`: open the local 3D operations room.
- `cd [path]`: change working directory (defaults to home directory when omitted).

Modules and options:
- `catalog`: list registered modules.
- `search <name|id|category>`: search registered modules.
- `inspect <module-id>`: show module metadata and status.
- `select <module-id>`: select a module with `implemented` status and update the prompt to `tsp[<module-id>]>`.
- `deselect`: clear the selected module and return to `tsp>`.
- `categories`: list the 15 module categories and module counts.
- `configure`: show standard and advanced options for the selected module.
- `set <name> <value>`: validate and set an option on the selected module.
- `unset <name>`: clear an option value and restore its default.
- `reset`: reset configured options and raw arguments for the selected module.
- `arguments [arg ...]`: set raw argument tokens, or print current tokens.
- `validate`: validate required options, types, bounds, conflicts, and raw arguments.
- `execute`: start the selected module in a new background session.

Sessions, results, and artifacts:
- `sessions`: list session IDs, modules, statuses, and start times.
- `session info <id>`: show metadata and summary for one session.
- `session logs <id>`: print captured output for one session.
- `session stop <id>`: cancel a running session and wait for completion.
- `activity`: summarize session counts by status.
- `results`: list persisted execution results.
- `result inspect <id>`: show result metadata and artifact locations.
- `artifacts`: list stored output artifacts.
- `artifact inspect <id>`: show artifact metadata and path.
- `export result <id> <path>`: export result metadata as JSON without overwriting existing files.
- `export artifact <id> <path>`: export raw artifact bytes without overwriting existing files.

## Project layout

```text
cmd/threadspire/        CLI entrypoint
internal/console/       readline loop, banner, parser, command dispatch, native shell
internal/viewer/        embedded 3D viewer, GLB assets, local HTTP and SSE server
internal/visualization/ event contract, chain mapping, subscriber hub
internal/module/        registry, option validation, manifest loader, command/HTTP runtime
internal/session/       session lifecycle, output cap, secret redactor
internal/storage/       persistent JSON results and raw artifacts
assets/3d/              editable room scene and chain model exports
scripts/3d/             Blender scene builder
modules/                manifest based modules (<category>/<submodule>/module.json)
docs/                   module configuration guide
```

## Modules

Module IDs follow `category/submodule` (for example `password-attacks/john`) and load at startup from `modules/` (override with `THREADSPIRE_MODULES`). Registered statuses are `implemented`, `experimental`, and `unavailable`; only `implemented` modules can be selected.

The 15 registered categories are:

| ID | Category | Slug |
| --- | --- | --- |
| 01 | Recon | `recon` |
| 02 | Enumeration | `enumeration` |
| 03 | Vulnerability Analysis | `vulnerability-analysis` |
| 04 | Web App | `web-app` |
| 05 | Exploitation | `exploitation` |
| 06 | Password Attacks | `password-attacks` |
| 07 | PrivEsc | `privesc` |
| 08 | Active Directory | `active-directory` |
| 09 | Pivoting-Lateral Movement | `pivoting-lateral-movement` |
| 10 | Reporting-Templates | `reporting-templates` |
| 11 | Shells | `shells` |
| 12 | CMD-PowerShell | `cmd-powershell` |
| 13 | Network Analysis | `network-analysis` |
| 14 | Cryptography | `cryptography` |
| 15 | Social Engineering | `social-engineering` |


## Execution, storage, and native shell

- **Option isolation**: option values and raw arguments are isolated per module. Values marked `sensitive` display as `[redacted]` in `configure`, session logs, summaries, and error text.
- **Session execution**: `execute` runs modules asynchronously with sequential IDs (`S000001`, ...). Output is capped at 256 KiB per session. Command modules invoke `exec.CommandContext` with separate argv (no shell); HTTP modules support GET/POST with verified TLS, same-host redirects, and a 256 KiB body limit.
- **Persistence**: finished sessions write results (`R-<hex>.json`) and non-empty artifacts (`A-<hex>.json` and `A-<hex>.log`) under the user config directory:
  - Linux: `$XDG_CONFIG_HOME/threadspire` or `~/.config/threadspire`
  - macOS: `~/Library/Application Support/threadspire`
  - Windows: `%AppData%\threadspire`
  Directories use mode `0700` and files use `0600` on Unix systems, written via same-directory temp files and no-replace links.
- **Native shell**: unrecognized commands pass straight to `$SHELL -c` (Unix) or `%COMSPEC% /C` (Windows). `cd` updates the console's own working directory.
- **Terminal rendering**: artwork from `internal/console/banner.ans` keeps ANSI colors on truecolor terminals and strips escapes otherwise. Prompt (`#E5484D`) and metadata colors respect `NO_COLOR`, `TERM=dumb`, and redirected output. Tab completion is not implemented yet.

## Development checks

```sh
gofmt -w cmd internal
go test -race ./...
go vet ./...
```
