# symbols

A fast, polyglot source code intelligence CLI. Extract symbols, parse imports, trace dependencies, and analyze impact — all from the command line.

No language server required. No build step for your projects. Just point it at your code.

`symbols` is stateless and index-free: every command reads the working tree as it exists now. It is designed for exact structural checks in local workflows, automation, and CI—not as a persistent semantic knowledge graph.

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![MCPAmpel](https://img.shields.io/endpoint?url=https://mcpampel.com/badge/Jordan-Horner/symbols.json)](https://mcpampel.com/repo/Jordan-Horner/symbols)

<a href="https://glama.ai/mcp/servers/Jordan-Horner/symbols">
  <img width="380" height="200" src="https://glama.ai/mcp/servers/Jordan-Horner/symbols/badge" alt="symbols MCP server" />
</a>

## Table of contents

- [Why this exists](#why-this-exists)
- [How it saves context](#how-it-saves-context)
- [What it does](#what-it-does)
- [Install](#install)
- [Language support](#language-support)
- [Usage](#usage)
  - [Symbol extraction](#symbol-extraction)
  - [Import parsing](#import-parsing)
  - [Dependency queries](#dependency-queries)
  - [Impact analysis](#impact-analysis)
  - [Project graph summary](#project-graph-summary)
  - [Symbol edges](#symbol-edges)
  - [JSON output](#json-output)
  - [Shorthand](#shorthand)
  - [Symbol search](#symbol-search)
- [MCP server](#mcp-server)
- [How it works](#how-it-works)
- [Project root detection](#project-root-detection)
- [Limitations](#limitations)
- [License](#license)

## Why this exists

`symbols` is for the moments when you need to understand a codebase quickly without opening 30 files first.

Common pain points it targets:

- You are about to change a file and need to know blast radius immediately.
- You are onboarding to an unfamiliar repo and need a map, not a scavenger hunt.
- You are reviewing a PR and want concrete dependency and ownership signals.
- You are using AI coding tools and need reliable, structured project context on demand.

Instead of manually reconstructing context from editor tabs, grep output, and memory, `symbols` gives you the structural view in one step.

## How it saves context

`symbols` saves context in two practical ways:

1. It externalizes code structure into fast, repeatable queries (`list`, `deps`, `dependents`, `impact`, `graph`, `search`) so you do not have to rebuild mental maps every session.
2. It exposes the same model through MCP (`syms mcp`) so agents and tools can fetch fresh project facts directly, rather than relying on stale chat history or guessed file relationships.

Net effect:

- less re-reading
- fewer "what will this break?" surprises
- faster onboarding and safer refactors
- more useful AI assistance because context is retrieved, not improvised
- lower cost from fewer exploratory engineering cycles and reduced AI token spend on repo re-discovery

## What it does

```
syms list server.py           # functions, classes, constants, variables
syms imports server.py        # parsed import statements
syms deps server.py           # files this file imports from
syms dependents server.py     # files that import this file
syms impact server.py         # full impact analysis (direct + transitive)
syms graph .                  # project-wide dependency summary
syms search User              # find symbols by name across a project
syms refs UserService         # definition + reference edges for a symbol
syms exports src/             # public/exported symbols only
syms changed                  # file-level impact of the current git diff
syms mcp                      # run as MCP server for AI tools
```

## Install

Download the archive for your OS and processor from the [GitHub release](https://github.com/Jordan-Horner/symbols/releases). The companion installer is available in builds from this branch and releases starting with v1.0.4. Extract the archive, open a terminal in the extracted folder, and run the command for each client you use.

| Client | macOS or Linux | Windows PowerShell |
|---|---|---|
| Codex | `./syms install codex` | `.\syms.exe install codex` |
| Claude Code | `./syms install claude` | `.\syms.exe install claude` |

The installer copies the executable into `~/.local/share/syms/bin` and installs a personal `syms-first` skill. Reinstalling updates the executable and preserves your edits to the installed skill. To refresh the bundled instructions, move your existing skill file aside and run the installer again. Start a new agent session. The skill provides the absolute executable path, so the agent can run syms without a PATH change or MCP configuration. To use the CLI yourself, add that bin directory to PATH. You can also register the installed executable as an MCP server using the commands below.

The skill directs both clients to read project docs, use syms against the working tree, and escalate unresolved call-path or symbol-impact questions to GitNexus when a current index is available. If GitNexus is unavailable, the agent checks the relevant source. MCP clients receive the same guidance at initialization.

To build from source, install Go (see `go.mod`) and a C/C++ toolchain. With CGO enabled, run `go build -o syms .` on macOS/Linux or `go build -o syms.exe .` on Windows. Then use the corresponding install command above.

## Language support

Symbol extraction uses tree-sitter for full AST parsing (function signatures with parameters, classes, types, constants). Import parsing and dependency resolution use regex.

| Language | Symbols | Import parsing | Dependency resolution |
|---|---|---|---|
| Python | tree-sitter (functions, classes, constants, variables) | regex | Relative + absolute imports |
| TypeScript | tree-sitter | regex | `tsconfig.json` path aliases, relative paths, `index.ts` |
| JavaScript | tree-sitter | regex | Same as TypeScript (also reads `jsconfig.json`) |
| Svelte | tree-sitter (script block) | regex | Same as TypeScript |
| Go | tree-sitter | regex | `go.mod` module prefix, package directories |
| Java | tree-sitter | regex | Dot-to-slash, `src/main/java` prefix |
| Kotlin | tree-sitter | regex | Same as Java + `.kt` |
| Rust | tree-sitter | regex | `crate`/`self`/`super`, `mod.rs` |
| C# | tree-sitter | regex | Namespace-to-path, class name fallback |
| PHP | tree-sitter | regex | PSR-4 conventions, `require`/`include` |
| C/C++ | tree-sitter | — | — |
| Ruby | tree-sitter | — | — |
| Scala | tree-sitter | — | — |
| Bash | tree-sitter | — | — |

## Usage

### Symbol extraction

```sh
# Single file
syms list app.py

# Multiple files
syms list src/main.go src/handlers.go

# Recursive directory scan
syms list -r src/

# JSON output (for piping to other tools)
syms list --json app.py

# Pretty JSON output (human-readable)
syms list --json --pretty app.py

# Optional: include precise symbol ranges
syms list --json --ranges app.py

# Count symbols per file
syms list --count src/

# Filter by symbol kind (repeatable or comma-separated)
syms list --filter class src/
syms list --filter class,function src/
syms list --filter class --filter function src/
```

**Output:**

```
### `app.py` — 245 lines

  constant VERSION  # line 1
  constant API_URL  # line 3
  variable app  # line 5
  class Application  # line 12
  def __init__(self, config)  # line 15
  async def start(self)  # line 34
  def shutdown(self)  # line 78
```

**JSON ranges output (opt-in with `--ranges`):**

```json
[
  {
    "file": "/path/to/app.py",
    "lines": 245,
    "symbols": [
      {
        "name": "Application",
        "kind": "class",
        "line": 12,
        "start_line": 12,
        "end_line": 80,
        "start_col": 1,
        "end_col": 2
      }
    ]
  }
]
```

### Import parsing

```sh
syms imports server.py
```

**Output:**

```
### `server.py`

  from flask import Flask, jsonify  # line 1
  from .models import User, Post  # line 2
  import os  # line 3
```

### Dependency queries

```sh
# Direct dependencies
syms deps src/handlers.go

# Transitive (everything it depends on, recursively)
syms deps -t src/handlers.go

# Who imports this file?
syms dependents src/models.py

# Transitive dependents
syms dependents -t src/models.py
```

### Impact analysis

```sh
syms impact src/core/utils.py
```

**Output:**

```
### `src/core/utils.py` — impact analysis

  Direct dependents:     8
  Transitive dependents: 23

  Direct:
    src/api/handlers.py
    src/core/auth.py
    src/core/db.py
    ...

  Indirect (transitive):
    src/api/routes.py
    src/main.py
    tests/test_auth.py
    ...
```

### Project graph summary

```sh
syms graph .
```

**Output:**

```
Project dependency graph

  Files:              187
  Import edges:       562
  Unresolved imports: 43

  Most depended-on files:
    src/utils.py  (36 dependents)
    src/config.py  (33 dependents)
    src/models.py  (23 dependents)

  Heaviest importers:
    src/app.py  (28 imports)
    src/main.py  (24 imports)

  Circular dependencies (1):
    src/config.py <-> src/runner.py
```

### Symbol edges

```sh
# Find definition + reference edges for a symbol
syms refs UserService

# JSON output
syms refs --json UserService

# Include definition lines in references list
syms refs --json --include-definitions UserService

# Include range metadata on definitions
syms refs --json --ranges UserService
```

### JSON output

All commands support `--json` for machine-readable output:

```sh
syms impact --json src/utils.py | jq '.direct_dependents'
syms graph --json . | jq '.hot_spots[:5]'

# Optional: pretty-print JSON for humans
syms graph --json --pretty .

# Full edge map (file → its dependencies)
syms graph --json . | jq '.edges'

# What does a specific file depend on?
syms graph --json . | jq '.edges["src/app.py"]'
```

### Shorthand

The `list` subcommand is the default — you can omit it:

```sh
# These are equivalent:
syms list app.py
syms app.py

# Flags work too:
syms -r src/ --json
```

### Symbol search

```sh
# Find symbols by name (fuzzy: exact > prefix > contains)
syms search User

# JSON output
syms search --json handle

# Search in a specific project
syms search --root /path/to/project Config

# Search only specific symbol kinds
syms search --filter class User

# Optional: include precise symbol ranges in search results
syms search --json --ranges User
```

**Output:**

```
Found 3 symbols matching "User":

  class User  models.py:1
  class UserProfile  models.py:5
  function get_user(id)  api/handlers.py:12
```

## MCP server

Run `syms` as an MCP server for AI tool integration (e.g. Claude Code):

```sh
syms mcp
```

Exposes all functionality as MCP tools over stdio (JSON-RPC 2.0):

| Tool | Description |
|---|---|
| `syms_list` | Extract symbols from files |
| `syms_imports` | Parse import statements |
| `syms_deps` | File dependencies |
| `syms_dependents` | Reverse dependencies |
| `syms_impact` | Impact analysis |
| `syms_search` | Search symbols by name |
| `syms_refs` | Definition + reference edges for a symbol |
| `syms_graph` | Project dependency graph |
| `syms_exports` | Public/exported symbols |
| `syms_changed` | File-level impact of current git changes |
| `syms_flows` / `syms_trace` | Infer project execution flows or trace from one symbol |
| `syms_communities` / `syms_community` | Group related symbols and inspect a group |
| `syms_rename` | Preview whole-word replacements. Applying also changes matching comments, strings and unrelated identifiers. Each file is replaced individually. An error reports the point where the operation stopped. |

`syms_list` and `syms_search` accept optional `kinds: string[]` arguments to filter symbol kinds.
`syms_list` and `syms_search` also accept optional `include_ranges: boolean` for start/end line+column metadata (off by default).
Tool results are returned in `structuredContent` (not JSON text blobs in `content[].text`).

### Claude Code setup

After installing `syms`, configure it as an MCP server:

**Project-level** (recommended for teams):

Create `.mcp.json` in your project root:

```json
{
  "mcpServers": {
    "symbols": {
      "command": "syms",
      "args": ["mcp"]
    }
  }
}
```

Commit this file so your team gets the symbols server automatically.

For user-wide MCP registration, substitute the installed executable path printed by the installer. Start a new session after registration.

```sh
codex mcp add syms -- "/absolute/path/to/syms" mcp
claude mcp add --scope user syms -- "/absolute/path/to/syms" mcp
```

## How it works

**Symbol extraction** uses tree-sitter for full AST parsing. Each language has a compiled grammar (linked statically into the binary) that produces a syntax tree. The tool walks the tree to extract top-level declarations with names, kinds, line numbers, and function parameters. For Python, module-level assignments are also extracted as constants (UPPER_CASE) or variables.

**Import parsing** uses regex patterns tuned to each language's import syntax. This is fast and reliable for standard import forms without needing AST parsing.

**Dependency resolution** maps import specifiers to actual files on disk using language-specific conventions:
- Python: module dot-path to file path, relative import resolution
- Go: `go.mod` module name stripping, package-to-directory mapping
- Java/Kotlin: dot-to-slash convention, standard source root prefixes (`src/main/java/`)
- Rust: `crate`/`self`/`super` path resolution, `mod.rs` convention
- C#: namespace-to-path with progressive prefix stripping
- PHP: PSR-4 backslash-to-slash mapping, `require`/`include` path resolution

**Directory scanning** uses early pruning of `.git`, `node_modules`, `dist`, `build`, `vendor`, `target`, and other common non-source directories.

## Project root detection

For `deps`, `dependents`, `impact`, and `graph`, the tool auto-detects the project root by walking up the directory tree looking for the nearest `.git`, `package.json`, `pyproject.toml`, `tsconfig.json`, or `jsconfig.json`. Override with `--root`:

```sh
syms deps src/app.py --root /path/to/project
```

## Limitations

- **Convention-based resolution** — dependency resolution uses file path conventions, not compiler/build system integration. TypeScript/JavaScript `paths` from `tsconfig.json`/`jsconfig.json` are supported (including `extends`), but webpack/vite aliases defined outside tsconfig are not.
- **File-level granularity** — dependencies and impact are intentionally traced at the file level (import graph), not through a semantic call graph. Symbol references are textual whole-word matches.
- **C/C++ includes** — `#include` parsing and header resolution are not yet implemented. Symbol extraction works, but dependency tracing does not.
- **Ruby/Scala/Bash** — symbol extraction works via tree-sitter, but import parsing and dependency resolution are not implemented.
- **Dynamic imports** — Python's `importlib.import_module()`, JavaScript's computed `require()`, and similar dynamic patterns are not detected.
- **Monorepo boundaries** — the tool resolves imports within a single project root. Cross-package imports in monorepos may not resolve correctly.

## License

[MIT](LICENSE)
