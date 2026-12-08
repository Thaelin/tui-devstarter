# Repository instructions

## Build and test

- Requires Go 1.23 or newer and targets Windows.
- From the repository root, run `.\build.ps1` to produce `tui.exe` for Windows amd64. Use `go build -o tui.exe .\cmd\tui` to build for the current Windows architecture.
- Run the full test suite with `go test ./...`.
- Run a focused test with `go test ./internal/config -run '^TestActionsAndOverrides$'`; replace the package and test name to target another test.

## Architecture

- `cmd/tui` is the CLI entry point: it parses flags and subcommands, loads configuration and cached state, coordinates scans and project selection, resolves actions/hosts, and invokes the launcher.
- `internal/config` parses TOML, applies defaults and validation, resolves actions and project overrides, and normalizes paths. `internal/scanner` discovers projects from configured roots and markers, then adds pinned paths. `internal/store` manages the JSON project cache, launch metadata, sorting, and pruning.
- `internal/tui` contains the interactive project picker and action/host prompts. `internal/launcher` builds and runs Windows Terminal or current-console commands. Custom Windows Terminal actions use the executable's internal handoff so action environment overrides are applied inside the terminal process.
- Configuration and dynamic cache are separate: `config.toml` is user-authored configuration; `projects.json` is generated state. Both are stored under the `tui` directory in `os.UserConfigDir()`.

## Repository-specific conventions

- Keep the Windows-only contract: builds and launcher behavior rely on Windows APIs and executables. `build.ps1` explicitly builds `GOOS=windows GOARCH=amd64`.
- Use `config.Path` and `config.Key` when resolving or comparing project paths. Comparisons are cleaned and case-insensitive to match Windows path behavior.
- Preserve the `shell` action as the built-in directory-opening action. Configured actions retain TOML order; `shell` is appended unless explicitly placed in the actions list. Host aliases should be normalized through `config.Host`.
- Scans return an error rather than a partial result. Automatic refresh may retain the prior cache on failure; forced `refresh` reports the failure without replacing it. When rescanning, preserve each project's `LastUsed` and `LaunchCount`.
- Persist configuration and cache through `internal/fileutil.Write`, which replaces files atomically; avoid direct writes for these persistent files.
- Pass executable arguments as separate values when building launcher commands. Custom action commands are intentionally shell strings: PowerShell syntax is used for `wt-pwsh`, and CMD syntax for `wt-cmd` and `current`.
