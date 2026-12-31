# Build and test Moshpit

[← All docs](README.md)

## Build from source

From the repository root, build both `pit` and `moshpit` with the [Go version in go.mod](../go.mod) or later.

```sh
go install ./cmd/...
```

To update a source build, pull the latest changes and repeat the install command.

## Run the development server

Install [Air](https://github.com/air-verse/air) for automatic rebuilds. Each rebuild restarts the server and cancels active work. Use a separate data directory to keep your regular chats active.

```sh
PIT_DATA_DIR="$HOME/.moshpit-dev" ./run.sh
```

## Run tests

```sh
go test -race ./...
```

The optional live test sends prompts through each installed agent CLI. It uses your accounts and can incur charges.

```sh
PIT_LIVE=1 go test ./internal/harness -run TestLiveHarness -count=1 -v
```
