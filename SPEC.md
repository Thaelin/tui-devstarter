# Technical Specification: `tui`

## 1. Overview & Objectives
`tui` is a lightweight, fast, single-binary Windows CLI launcher written in Go. It scans configured workspace directories for software projects, tracks usage metadata, and presents an interactive terminal UI (TUI) to pick a project, an action (built-in directory shell or custom user-defined commands like Copilot), and a terminal host (`wt-pwsh`, `wt-cmd`, or `current`). It launches the session in a new Windows Terminal window with a custom title or in the current terminal.

### Core Design Principles
* **Fast Startup:** Read cached project metadata from disk when available; perform filesystem scans only on demand or when cache TTL expires.
* **Two-Tier Persistence:** Separate static human-authored rules (`config.toml`) from dynamic application state (`projects.json`).
* **Extensible Action System:** Ship with a single built-in `shell` action ("Open Directory") while allowing users to define, name, and order any number of custom actions in `config.toml` (e.g., `copilot`, `opencode`, `test-runner`).
* **Clean Process Handoff:** Spawn new terminal windows detached (`cmd.Start()`); run current-terminal sessions attached to the existing console.
* **Windows Only:** Build and support the application on Windows; Unix, Linux, macOS, and WSL hosts are out of scope.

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
tui/
├── cmd/
│   └── tui/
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
│       ├── launcher.go          # Launcher interface & command builder
│       └── launcher_windows.go  # Windows Terminal and current-console hosts
├── go.mod
├── go.sum
└── SPEC.md
```

---

## 4. Data Models & Persistence

### 4.1 Configuration File (`%AppData%\tui\config.toml`)

Resolved as `tui\config.toml` under the Windows directory returned by `os.UserConfigDir()`, normally `%AppData%`. Created automatically with sensible defaults (including a sample `copilot` action) on first run if missing.

Only the `shell` action is built into the binary. All other actions are user-defined under `[[actions]]`, an ordered TOML array of tables so the TUI preserves the user's display order.

```toml
# Global defaults
default_action = "copilot"    # Must match "shell" or a configured action id
default_host = "wt-pwsh"      # Options: wt-pwsh, wt-cmd, current
cache_ttl_hours = 24
max_scan_depth = 2

# Root directories to discover projects
scan_roots = [
  '~\projects'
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
5. Preserve existing `LastUsed` and `LaunchCount` values from the previous `projects.json` when re-indexing.

### 5.3 Sorting & Ranking (`internal/store`)
Sort projects before displaying in the TUI using the following priority:
1. Projects with `LastUsed` timestamps, ordered most recent first.
2. Alphabetical by `Name` for never-launched projects.

### 5.4 Interactive TUI Flow (`internal/tui`)
1. **Step 1 — Select Project:** Filterable list displaying `Name` and shortened `Path` with marker badge (e.g., `my-api [go.mod]`).
2. **Step 2 — Select Action:**
   * Displays all configured `[[actions]]` using their custom `name` plus the pre-included `Open Directory` (`shell`) option.
   * Pre-selects `override.action` -> `config.default_action`.
3. **Step 3 — Select Terminal Host:**
   * Options: `Windows Terminal (PowerShell)`, `Windows Terminal (CMD)`, `Current Terminal`.
   * Pre-selects `override.host` -> `config.default_host`.
   * *Quick Mode (`--quick` / `-q`):* Skips Steps 2 and 3, immediately using the resolved defaults for the selected project.

### 5.5 Terminal Host Execution (`internal/launcher`)

All new-window launches run detached (`cmd.Start()`) so `tui` exits immediately. Their window title defaults to `project.Name` unless overridden in `config.toml`. When `action.ID == "shell"` (`action.Command == ""`), the terminal opens straight to the interactive prompt in `project.Path`. Custom commands are shell command strings: `wt-pwsh` uses PowerShell, while `wt-cmd` and `current` use CMD. Users must write commands compatible with the selected host.

#### Windows Hosts (`launcher_windows.go`)

| Host ID | Custom Action (`action.Command != ""`) | Built-in `shell` Action (`action.Command == ""`) |
| :--- | :--- | :--- |
| `wt-pwsh` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> pwsh.exe -NoExit -Command <Command>` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> pwsh.exe` |
| `wt-cmd` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> cmd.exe /K <Command>` | `wt.exe -w new new-tab --title <Title> --suppressApplicationTitle -d <Path> cmd.exe` |
| `current` | Runs `cmd.exe /C <Command>` attached to current `os.Stdin/Stdout/Stderr` in `project.Path` | Spawns `cmd.exe` attached to current console in `project.Path` |

Pass the title and path as separate process arguments, not as interpolated shell code. Set the child process working directory to `project.Path` and apply the action's environment variables. Wait for `current` sessions to finish; they do not change the parent shell's working directory.

---

## 6. CLI Interface & Flags

```text
Usage: tui [command] [flags]

Commands:
  (default)       Launch interactive TUI project picker
  add [path]      Add directory (defaults to '.') to pinned_projects in config.toml
  refresh         Force re-scan of scan_roots and update projects.json
  prune           Remove projects from cache whose paths no longer exist on disk
  actions         List all available actions (built-in shell + configured custom actions)
  config          Print resolved path to config.toml and open in the EDITOR environment variable's editor
  help            Show help; an unknown command also displays help

Flags:
  -q, --quick     Skip Action/Host prompts; use per-project overrides or global defaults
  -a, --action    Run a specific action ID directly without prompting (e.g., -a shell or -a copilot)
  -p, --project   Fuzzy match project name directly from CLI args (e.g., tui -p api -a copilot)
  -h, --help      Show help output
```

---

## 7. Edge Cases & Error Handling
* **Missing Executables:** Validate the selected host's required executables with `exec.LookPath()` before spawning; report which executable is missing. Do not parse custom commands to validate their executables: they may contain shell built-ins or compound commands, and the selected shell reports command errors.
* **Unknown Action ID:** If `-a <id>` or a configured default or override references an action ID removed from `config.toml`, gracefully fall back to prompting the user in the TUI instead of failing.
* **Deleted Directories:** If a cached project path no longer exists on selection, prompt the user to remove it from `projects.json` rather than crashing.
* **First-Run Experience:** If `config.toml` does not exist, generate a commented default file (including an example `copilot` action entry), run an initial scan, and notify the user where the config was created.

---

## 8. Implementation Milestones

1. **Milestone 1 (Core & Persistence):** Set up module structure, `config.toml` loader with built-in `shell` + configurable `[[actions]]` parsing, `scanner` directory walker, and atomic `projects.json` read/write.
2. **Milestone 2 (Windows Launcher):** Implement `launcher_windows.go` (`wt-pwsh`, `wt-cmd`, `current`) supporting both custom action commands and directory-only `shell` mode.
3. **Milestone 3 (Interactive TUI):** Wire up `charmbracelet/huh` with fuzzy filtering, dynamic action list rendering using user-defined names, pre-selected overrides or global defaults, and state updates (`LastUsed`, `LaunchCount`).
4. **Milestone 4 (CLI Ergonomics):** Add `--quick`, `-a <action-id>`, `-p <query>`, `actions`, `add`, `refresh`, and `prune` subcommands, plus a Windows build target (`GOOS=windows GOARCH=amd64`).