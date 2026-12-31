# Build and test Moshpit

[← All docs](README.md)

## Build from source

To build from source, run `go install ./cmd/...` in the repository root. Update a source build with `git pull --ff-only && go install ./cmd/...` using the same `GOBIN`.

## Run the development server

For development, install [Air](https://github.com/air-verse/air) on `PATH` and run the watcher.

```sh
./run.sh
```

Air rebuilds Moshpit when Go sources, module files, shell scripts or the embedded settings and color defaults change. On startup and after each successful build, `./run.sh` restarts both the server and the UI. **Restarting cancels active runs and disconnects all clients using the same data directory.** Use a separate `PIT_DATA_DIR` for development to keep your regular chats running.

Quit the UI to stop watching and leave the server running. To watch only the foreground server, run `./run.sh serve` and connect with `pit` in another terminal.

## Run tests

`go test -race ./...` runs the local tests. `PIT_LIVE=1 go test ./internal/harness -run TestLiveHarness -count=1 -v` also sends two short prompts per CLI in temporary directories. It skips missing CLIs and uses your provider accounts. Sign in first. Provider charges may apply.
