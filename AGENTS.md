# AGENTS.md

`owl` is a command-line tool, written in Go, that controls WiZ smart lights over the local network. It is the desktop counterpart of the OpenWiZLight Android app, which is expected in `../../android/openwizlight`.

## Build

- `make build` builds `bin/owl`, `make test` runs the tests, `make lint` runs `go vet` and staticcheck, and `make fmt` formats.
- When not already in the Nix dev shell, the Makefile runs commands through `nix develop`. Go isn't expected outside it.
- `nix build` builds the package. In a Git checkout, flakes only see tracked files, so `git add` new files first.
- Use only the standard library. If a dependency is ever added, `vendorHash` in `flake.nix` must be set.

## Layout

- `cmd/owl/`: the entry point; it connects the real terminal, files and network to `cli.App`.
- `internal/wiz/`: the WiZ protocol. It knows nothing about the CLI or settings.
  - `client.go`: requests to one device, and the socket helpers.
  - `discovery.go`, `watch.go`: broadcast discovery and push updates.
  - `message.go`: request encoding, signing and keys.
  - `pilot.go`, `capabilities.go`, `scenes.go`, `color.go`: pure parsing and conversion.
- `internal/cli/`: the commands. `cli.go` has the command table, `devices.go` turns DEVICE arguments into devices.
- `internal/store/`: the config file (signing key, names) and the cache of capabilities by MAC.
- `internal/fakebulb/`: a WiZ device on loopback, for tests.
- `dms-plugin/`: a Dux Modular Shell dash tab that runs `owl`. It depends on the `--json` output of `list`, `info` and `scenes`, and on errors starting with `owl: `. `lights.js` holds its pure functions.

## WiZ protocol

- `docs/wiz-protocol.md` is the reference. Check it before changing `internal/wiz/`; the Android app's `wiz/` package and pywizlight are the next places to look.
- Expected values in tests come from pywizlight's tests or from running pywizlight. Don't change them to make a test pass.
- An error reply of -32602 to an unsigned write is the sign that a device needs a key. `"env":"pro"` in replies isn't.

## Testing

- Test commands through `cli.App.Run` against `fakebulb`. Tests must not reach the real network, so build clients with `Bulb.Client`, not `wiz.NewClient`.
- Don't run commands that change real lights unless asked. `owl list` and `owl info` only read.

## Conventions

- Prefer a functional style: pure functions, values copied rather than modified, and effects kept at the edges.
- Output goes to stdout and problems to stderr. Exit codes are 0 for success, 1 for failure and 2 for wrong usage.
- Never print the signing key or accept it as an argument.
- Add a short doc comment to any function whose purpose isn't obvious.
