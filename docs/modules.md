# Module Configuration (`module.json`)

Manifest based modules live under `modules/`. Included modules: `enumeration/ffuf` and `password-attacks/john`.

## Console workflow

```text
tsp> catalog
tsp> search john
tsp> inspect password-attacks/john
tsp> select password-attacks/john
tsp[password-attacks/john]> configure
tsp[password-attacks/john]> set HASH_FILE /path/to/hashes.txt
tsp[password-attacks/john]> set WORDLIST /path/to/wordlist.txt
tsp[password-attacks/john]> arguments --format=raw-md5
tsp[password-attacks/john]> validate
tsp[password-attacks/john]> execute
tsp> sessions
```

Inspect finished runs with `session info <id>`, `session logs <id>`, `results`, and `artifacts`.

## Location and loading

```text
modules/
└── <category>/
    └── <submodule>/
        └── module.json
```

Loading rules:
- Folder names `<category>` and `<submodule>` must match `id` (`<category>/<submodule>`).
- `category` must be one of the 15 registered categories.
- Module IDs must be unique.
- Startup reads `modules/` next to the executable, falling back to `modules/` in the working directory. Set `THREADSPIRE_MODULES` to point elsewhere.
- Manifest changes require restarting ThreadSpire.

## When Go code is required

| Module type | Go changes needed? | How to add |
| --- | --- | --- |
| CLI tool on `PATH` | No | `kind: "command"` with executable name |
| Local script or binary | No | Place binary in module directory and use a relative path |
| HTTP(S) GET/POST API | No | `kind: "http"` with URL, query, headers, and body |
| Custom output parser or non-HTTP protocol | Yes | Add a Go executor in `internal/module` |

ThreadSpire does not clone repositories or build tools automatically. Executed binaries inherit the OS permissions of the user running ThreadSpire.

## Manifest format

Manifests are capped at 1 MiB, and unknown fields fail startup validation.

```json
{
  "id": "recon/local-check",
  "name": "Local Check",
  "category": "recon",
  "description": "Runs a local command with validated arguments.",
  "status": "implemented",
  "kind": "command",
  "executable": "whoami",
  "args": [],
  "timeout_seconds": 30,
  "options": []
}
```

- `status`: `implemented` (default), `experimental`, or `unavailable`. Only `implemented` modules can be selected.
- `kind`: `command` or `http`.
- `timeout_seconds`: execution timeout from `1` to `3600` seconds (default `60`). Overridden by a `TIMEOUT` option if defined.

Option fields:

```json
{
  "name": "TARGET",
  "description": "Address to pass to the tool.",
  "type": "string",
  "layer": "standard",
  "required": true,
  "default": "",
  "sensitive": false
}
```

- `type`: `string`, `integer` (supports `min` and `max`), `boolean`, `path`, or `enum` (requires `values`).
- `layer`: `standard` or `advanced`.
- `conflicts`: option names that cannot be set together with this option.
- `sensitive: true`: redacts the value as `[redacted]` in `configure`, session logs, summaries, and errors.

Placeholders formatted as `{OPTION_NAME}` substitute directly into one argument or parameter value without shell splitting or environment variable expansion.

## Target scope (`scope`)

For network tools that accept a target IP, add `scope` pointing to two required `string` options:

```json
"scope": {"target_option": "TARGET", "cidr_option": "SCOPE"}
```

Before execution, ThreadSpire verifies that `TARGET` is a valid single IP inside the `SCOPE` CIDR block. Scoped modules cannot enable `append_raw_arguments`.

## Command manifests

### 1. Executable on `PATH`

```json
{
  "id": "enumeration/local-user",
  "name": "Local User",
  "category": "enumeration",
  "description": "Displays the current local account.",
  "kind": "command",
  "executable": "whoami",
  "args": [],
  "timeout_seconds": 10
}
```

### 2. Local binary in module directory

Place the binary at `modules/recon/local-check/tools/local-check` (with `+x` permissions on Linux):

```json
{
  "id": "recon/local-check",
  "name": "Local Check",
  "category": "recon",
  "description": "Runs local-check binary inside the module directory.",
  "kind": "command",
  "executable": "tools/local-check",
  "args": ["--target", "{TARGET}"],
  "scope": {"target_option": "TARGET", "cidr_option": "SCOPE"},
  "timeout_seconds": 60,
  "options": [
    {
      "name": "TARGET",
      "description": "Target IP.",
      "type": "string",
      "layer": "standard",
      "required": true
    },
    {
      "name": "SCOPE",
      "description": "Allowed CIDR block.",
      "type": "string",
      "layer": "standard",
      "required": true
    }
  ]
}
```

Rules for `command`:
- Relative executable paths and their symlinks must stay inside the module directory.
- Common shell executables (`sh`, `bash`, `dash`, `zsh`, `cmd`, `powershell`, `pwsh`, and similar) are rejected at load time.
- `append_raw_arguments` (default `false`) appends tokens from the `arguments` command after manifest `args`.

## HTTP manifests

Supports HTTP(S) `GET` and `POST` with query parameters, headers, and a JSON body:

```json
{
  "id": "web-app/search-api",
  "name": "Search API",
  "category": "web-app",
  "description": "Queries an internal search API.",
  "kind": "http",
  "url": "https://api.example.internal/v1/search",
  "method": "POST",
  "timeout_seconds": 20,
  "query": {"source": "threadspire"},
  "headers": {"Authorization": "Bearer {API_TOKEN}"},
  "body": {"query": "{QUERY}"},
  "options": [
    {
      "name": "QUERY",
      "description": "Search text.",
      "type": "string",
      "layer": "standard",
      "required": true
    },
    {
      "name": "API_TOKEN",
      "description": "API bearer token.",
      "type": "string",
      "layer": "advanced",
      "required": true,
      "sensitive": true
    }
  ]
}
```

Rules for `http`:
- Option placeholders are not allowed in `url`; place them in `query`, `headers`, or `body`.
- `query` values are URL-encoded, and placeholders inside `body` are JSON-encoded.
- Cross-host and cross-scheme redirects are not followed, redirects are capped at 5, and responses are capped at 256 KiB. Any status outside 2xx marks the session as `failed`.
