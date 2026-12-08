# Technical Specification: `projlaunch`

## 1. Overview & Objectives
`projlaunch` is a lightweight, fast, single-binary CLI launcher written in Go. It scans configured workspace directories for software projects, tracks usage metadata, presents an interactive terminal UI (TUI) to pick a project, an action (built-in directory shell or custom user-defined commands like Copilot), and a terminal host (`wt-pwsh`, `wt-cmd`, `pwsh`, `cmd`, Unix terminals), and spawns the session in a new window with a custom title.

### Core Design Principles
* **Zero-Latency Startup:** Read cached project metadata from disk so the TUI renders in < 10 ms; perform filesystem scans only on demand or when cache TTL expires.
* **Two-Tier Persistence:** Separate static human-authored rules (`config.toml`) from dynamic application state (`projects.json`).
* **Extensible Action System:** Ship with a single built-in `shell` action ("Open Directory") while allowing users to define, name, and order any number of custom actions in `config.toml` (e.g., `copilot`, `opencode`, `test-runner`).
* **Clean Process Handoff:** Spawn external GUI terminal windows detached (`cmd.Start()`) or replace the current process cleanly on Unix (`syscall.Exec`) without leaving orphaned wrapper processes.
* **Cross-Platform Compilation:** Isolate OS-specific process attributes (`CREATE_NEW_CONSOLE` vs. `syscall.Exec`) behind Go build tags (`//go:build windows` and `//go:build !windows`).

---

## 2. Technology Stack & Dependencies
* **Language:** Go 1.23+
* **TUI Library:** `github.com/charmbracelet/huh` (fuzzy-filterable select lists & forms)
* **Config Parser:** `github.com/BurntSushi/toml`
* **CLI Flags/Subcommands:** Standard library `flag`
* **State Serialization:** Standard library `encoding/json`

---

## 3. Directory & Package Structure

```text
projlaunch/
├── cmd/
│   └── projlaunch/
│       └── main.go              # Entrypoint, CLI flags, subcommand routing
├── internal/
│   ├── config/
│   │   └── config.go            # TOML config loading, defaults, action resolution, path expansion (~)
│   ├── store/
│   │   └── store.go             # JSON cache persistence, atomic writes, recency sorting
│   ├── scanner/
│   │   └── scanner.go           # Directory walker, marker detection, ignore filtering
│   ├── tui/
│   │   └── form.go              # Charm huh interactive picker (Project -> Action -> Host)
│   └── launcher/
│       ├── launcher.go          # Common launcher interface & command builder
│       ├── launcher_windows.go  # //go:build windows (wt.exe, pwsh, cmd, CREATE_NEW_CONSOLE)
│       └── launcher_unix.go     # //go:build !windows (kitty, alacritty, tmux, syscall.Exec)
├── go.mod
├── go.sum
└── SPEC.md
```

---

## 4. Data Models & Persistence

### 4.1 Configuration File (`~/.config/projlaunch/config.toml`)
Resolved via `os.UserConfigDir()`. Created automatically with sensible defaults (including a sample `copilot` action) on first run if missing.

Only the `shell` action is built into the binary. All other actions are user-defined under `[[actions]]` (an ordered TOML array of tables so the TUI preserves the user's exact display order) or `[actions.<id>]`.

```toml
# Global defaults
default_action = "copilot"    # Must match "shell" or a configured action id
default_host = "wt-pwsh"      # Options: wt-pwsh, wt-cmd, pwsh, powershell, cmd, current
cache_ttl_hours = 24
max_scan_depth = 2

# Root directories to discover projects
scan_roots = [
  "~/projects"
]

# Explicit project directories outside scan_roots
pinned_projects = []

# Directory names skipped during recursive scanning
ignore_dirs = [
  ".git",
  "node_modules",
  "target",
  "vendor",
  "bin",
  "obj",
  ".idea",
  ".vscode"
]

# Files/directories that identify a folder as a project root
project_markers = [
  ".git",
  "go.mod",
  "pom.xml",
  "build.gradle",
  "build.gradle.kts",
  "package.json",
  "Cargo.toml"
]

# Custom User-Defined Actions
# Note: "shell" ("Open Directory") is always pre-included automatically.
# Add as many custom actions as desired and name them freely.
[[actions]]
id = "copilot"
name = "Start GitHub Copilot"
command = "gh copilot"

[[actions]]
id = "opencode"
name = "OpenCode Assistant"
command = "opencode"

[[actions]]
id = "copilot-fix"
name = "Copilot: Explain & Fix"
command = "gh copilot suggest"

# Optional per-project overrides (keyed by folder name or absolute path)
[overrides."legacy-service"]
host = "cmd"
action = "shell"
title = "Legacy Service [CMD]"
```

### 4.2 Config & State Go Structs (`internal/config` & `internal/store`)

```go
type ActionConfig struct {
    ID      string            `toml:"id"`
    Name    string            `toml:"name"`              // Custom display label shown in TUI
    Command string            `toml:"command"`           // Empty for built-in "shell" action
    Env     map[string]string `toml:"env,omitempty"`     // Optional environment variables for this action
}

type ProjectOverride struct {
    Host   string `toml:"host,omitempty"`
    Action string `toml:"action,omitempty"`
    Title  string `toml:"title,omitempty"`
}

type ProjectRecord struct {
    Name            string    `json:"name"`
    Path            string    `json:"path"`
    DetectedType    string    `json:"detected_type"`              // Primary marker found (e.g., "go.mod", ".git")
    LastUsed        time.Time `json:"last_used"`
    LaunchCount     int       `json:"launch_count"`
    PreferredAction string    `json:"preferred_action,omitempty"` // "shell" or custom ActionConfig.ID
    PreferredHost   string    `json:"preferred_host,omitempty"`
}

type StateStore struct {
    LastIndexed time.Time       `json:"last_indexed"`
    Projects    []ProjectRecord `json:"projects"`
}
```

---

## 5. Functional Requirements

### 5.1 Action Resolution (`internal/config`)
1. **Pre-included `shell` Action:** The application always registers a built-in action with `ID: "shell"`, `Name: "Open Directory"`, and `Command: ""`.
   * Users may optionally customize its display label via `shell_label = "Open Terminal Here"` in `config.toml`, or override its position by explicitly referencing `id = "shell"` in `[[actions]]`. If not explicitly placed in `[[actions]]`, `shell` is appended after user-defined actions (or shown first if no custom actions exist).
2. **Custom Actions:** Every `[[actions]]` entry in `config.toml` requires a unique `id`, a human-readable `name`, and a non-empty `command` string.
3. **Validation:** On config load, reject duplicate action `id`s and warn if `default_action` does not match `"shell"` or any defined `action.id`.

### 5.2 Project Discovery (`internal/scanner`)
1. Walk each path in `scan_roots` up to `max_scan_depth`.
2. Skip hidden directories (starting with `.`) and any directory matching `ignore_dirs`.
3. When a directory contains any entry in `project_markers`:
   * Register it as a `ProjectRecord`.
   * Do **not** recurse deeper into subdirectories of a matched project to avoid indexing nested submodules/packages as separate projects.
4. Merge `pinned_projects` into the discovered list, deduplicating by canonical absolute path (`filepath.Clean`).
5. Preserve existing `LastUsed`, `LaunchCount`, `PreferredAction`, and `PreferredHost` values from the previous `projects.json` when re-indexing.

### 5.3 Sorting & Ranking (`internal/store`)
Sort projects before displaying in the TUI using the following priority:
1. Projects with `LastUsed` timestamps, ordered most recent first.
2. Alphabetical by `Name` for never-launched projects.

### 5.4 Interactive TUI Flow (`internal/tui`)
1. **Step 1 — Select Project:** Filterable list displaying `Name` and shortened `Path` with marker badge (e.g., `my-api [go.mod]`).
2. **Step 2 — Select Action:**
   * Displays all configured `[[actions]]` using their custom `name` plus the pre-included `Open Directory` (`shell`) option.
   * Pre-selects `override.action` -> `project.PreferredAction` -> `config.default_action`.
3. **Step 3 — Select Terminal Host:**
   * Options: `Windows Terminal (PowerShell)`, `Windows Terminal (CMD)`, `PowerShell (Standalone)`, `Command Prompt (Standalone)`, `Current Terminal`.
   * Pre-selects `override.host` -> `project.PreferredHost` -> `config.default_host`.
   * *Quick Mode (`--quick` / `-q`):* Skips Steps 2 and 3, immediately using the resolved defaults for the selected project.

### 5.5 Terminal Host Execution (`internal/launcher`)

All new-window launches run detached (`cmd.Start()`) so `projlaunch` exits immediately. Window title defaults to `project.Name` unless overridden in `config.toml`. When `action.ID == "shell"` (`action.Command == ""`), the terminal opens straight to the interactive prompt in `project.Path`.

#### Windows Hosts (`launcher_windows.go`)

| Host ID | Custom Action (`action.Command != ""`) | Built-in `shell` Action (`action.Command == ""`) |
| :--- | :--- | :--- |
| `wt-pwsh` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> pwsh.exe -NoExit -Command <Command>` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> pwsh.exe` |
| `wt-cmd` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> cmd.exe /K <Command>` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> cmd.exe` |
| `pwsh` | `pwsh.exe -NoExit -Command "$Host.UI.RawUI.WindowTitle = '<Title>'; <Command>"` *(with `CREATE_NEW_CONSOLE`)* | `pwsh.exe -NoExit -Command "$Host.UI.RawUI.WindowTitle = '<Title>'"` *(with `CREATE_NEW_CONSOLE`)* |
| `powershell` | `powershell.exe -NoExit -Command "$Host.UI.RawUI.WindowTitle = '<Title>'; <Command>"` *(with `CREATE_NEW_CONSOLE`)* | `powershell.exe -NoExit -Command "$Host.UI.RawUI.WindowTitle = '<Title>'"` *(with `CREATE_NEW_CONSOLE`)* |
| `cmd` | `cmd.exe /K "title <Title> && <Command>"` *(with `CREATE_NEW_CONSOLE`)* | `cmd.exe /K "title <Title>"` *(with `CREATE_NEW_CONSOLE`)* |
| `current` | Runs `<Command>` attached to current `os.Stdin/Stdout/Stderr` in `project.Path` | Spawns subshell (`pwsh`/`cmd`) attached to current console in `project.Path` |

#### Unix / WSL Hosts (`launcher_unix.go`)
* `current`: Sets ANSI title (`\033]0;<Title>\007`), calls `os.Chdir(project.Path)`, and replaces process via `syscall.Exec` with the parsed `<Command>` (for custom actions) or `$SHELL` (for `shell`).
* `tmux`: Executes `tmux new-window -n <Title> -c <Path>` (appending `<Command>` if `action.Command != ""`).
* `wt-pwsh` / `wt-wsl` (when invoked from inside WSL): Calls `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle wsl.exe --cd <Path>` (appending `<Command>` if `action.Command != ""`).

---

## 6. CLI Interface & Flags

```text
Usage: projlaunch [command] [flags]

Commands:
  (default)       Launch interactive TUI project picker
  add [path]      Add directory (defaults to '.') to pinned_projects in config.toml
  refresh         Force re-scan of scan_roots and update projects.json
  prune           Remove projects from cache whose paths no longer exist on disk
  actions         List all available actions (built-in shell + configured custom actions)
  config          Print resolved path to config.toml and open in $EDITOR

Flags:
  -q, --quick     Skip Action/Host prompts; use saved per-project or global defaults
  -a, --action    Run a specific action ID directly without prompting (e.g., -a shell or -a copilot)
  -p, --project   Fuzzy match project name directly from CLI args (e.g., projlaunch -p api -a copilot)
  -h, --help      Show help output
```

---

## 7. Edge Cases & Error Handling
* **Missing Executables:** Before spawning, validate the target host/action binary with `exec.LookPath()`. If a custom action's command binary is missing, display an actionable error naming the action ID and missing executable; if `pwsh.exe` is missing, suggest falling back to `powershell` or `cmd`.
* **Unknown Action ID:** If `-a <id>` or `PreferredAction` references an action ID removed from `config.toml`, gracefully fall back to prompting the user in the TUI instead of failing.
* **Title Escaping:** Sanitize single quotes (`'` -> `''` in PowerShell) and shell metacharacters (`&`, `|`, `^` in CMD) when interpolating `project.Name` into `-Command` or `/K` strings.
* **Deleted Directories:** If a cached project path no longer exists on selection, prompt the user to remove it from `projects.json` rather than crashing.
* **First-Run Experience:** If `config.toml` does not exist, generate a commented default file (including an example `copilot` action entry), run an initial scan, and notify the user where the config was created.

---

## 8. Implementation Milestones

1. **Milestone 1 (Core & Persistence):** Set up module structure, `config.toml` loader with built-in `shell` + configurable `[[actions]]` parsing, `scanner` directory walker, and atomic `projects.json` read/write.
2. **Milestone 2 (Windows & Cross-Platform Launcher):** Implement `launcher_windows.go` (`wt-pwsh`, `wt-cmd`, `pwsh`, `cmd`) and `launcher_unix.go` supporting both custom action commands and directory-only `shell` mode with proper title escaping and `CREATE_NEW_CONSOLE`.
3. **Milestone 3 (Interactive TUI):** Wire up `charmbracelet/huh` with fuzzy filtering, dynamic action list rendering using user-defined names, pre-selected per-project defaults, and state updates (`LastUsed`, `LaunchCount`, `PreferredAction`, `PreferredHost`).
4. **Milestone 4 (CLI Ergonomics):** Add `--quick`, `-a <action-id>`, `-p <query>`, `actions`, `add`, `refresh`, and `prune` subcommands, plus cross-compile build targets (`GOOS=windows GOARCH=amd64`, `GOOS=linux GOARCH=amd64`).