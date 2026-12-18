# tui-devstarter

`tui-devstarter` is a Windows project launcher. It discovers projects, remembers recent use, and opens an action in Windows Terminal or the current console.

## Download

Download `tui-windows-amd64.exe` for Windows x64 or `tui-windows-arm64.exe` for Windows ARM64 from [GitHub Releases](https://github.com/Thaelin/tui-devstarter/releases). Rename the download to `tui.exe` and put it on your PATH to run it as `tui`.

## Build

Requires Go 1.23 or newer on Windows. Run `.\build.ps1` to build `tui.exe` for Windows amd64, or run `go build -o tui.exe .\cmd\tui` for the current Windows architecture. Put the executable on your PATH.

Windows Terminal (`wt.exe`) and PowerShell 7 (`pwsh.exe`) are required for the `wt-pwsh` host; `wt-cmd` requires Windows Terminal and CMD. The `current` host uses CMD and waits for the session to finish.

## Usage

On first run, `tui` creates `%AppData%\tui\config.toml` and a project cache at `%AppData%\tui\projects.json`. Edit the config with `tui config` (uses `EDITOR`, or Notepad). Set `scan_roots` to your workspace directories. If the default `~\projects` directory is missing on first run, the initial cache is empty and a warning is shown.

Run `tui` to filter and select a project, then choose an action and host. Type a fuzzy project search, use the arrow keys to select, and press Enter. Run `tui help` for usage; an unknown command also displays help. `tui -q` uses the project's overrides or global defaults. For example:

```powershell
tui -p api -a copilot -q
tui add C:\Projects\my-project
tui refresh
tui prune
tui actions
tui config
tui help
```

`-p` selects a unique fuzzy match or prompts when several projects match. An unknown action falls back to the action picker even in quick mode. A failed automatic scan retains the existing cache; `refresh` reports scan failures without replacing it. `prune` removes missing paths from the cache, not from `pinned_projects`.

Actions are ordered `[[actions]]` TOML entries with `id`, `name`, and `command`; `shell` is always available. `shell_label` changes its name, and a `[[actions]]` entry with `id = "shell"` places it among custom actions. Optional `[actions.env]` values override environment variables for that action. Overrides can be keyed by project folder name or absolute path; path overrides take precedence. Supported host IDs are `wt-pwsh`, `wt-cmd`, and `current` (aliases: `pwsh`, `powershell`, and `cmd`).

Custom commands are shell strings: use PowerShell syntax for `wt-pwsh`, and CMD syntax for `wt-cmd` and `current`. Windows Terminal may discard the invoking process's environment, so custom actions use an internal handoff to apply their environment inside the terminal and preserve command quoting. Action commands and environment values are encoded in that helper's command-line arguments and may be visible to local process inspection; do not put secrets there.

See `SPEC.md` for the configuration format and full behavior.
