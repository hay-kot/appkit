# Agent Guide — appkit

Application development kit

## Tooling

This repo uses [mise](https://mise.jdx.dev/) to pin developer tools (`go`, `golangci-lint`, `goreleaser`, `lefthook`). Run `mise install` once, then use the task aliases below.

## Common tasks

| Task                   | Purpose                                           |
| ---------------------- | ------------------------------------------------- |
| `mise run test`        | `go test ./...`                                   |
| `mise run coverage`    | Tests with `-race` + coverage profile             |
| `mise run lint`        | `golangci-lint run ./...`                         |
| `mise run fmt`         | `golangci-lint fmt` (applies gofumpt)             |
| `mise run tidy`        | `go mod tidy`                                     |
| `mise run check`       | `tidy` + `vet` + `lint` + format check + race tests (run this before a PR) |

## Conventions

- **Commit messages** follow Conventional Commits (`feat:`, `fix:`, `docs:`, `chore:`…). The goreleaser changelog groups depend on this prefix.
- **Formatter** is gofumpt (configured through golangci-lint v2). Do not run `gofmt` separately.
- **Lint** must pass cleanly before merging; `mise run check` is the full gate.
- **Public API** changes require a `godoc` comment on every exported symbol.
- **Package docs:** every package has a `README.md` that is its full guide, and every exported name must appear in it. `TestPackageDocs` in `docs_test.go` fails otherwise, and also checks that the package is in the root README table and in `llmtxt.txt`. Add an `Example` in the package's `example_test.go` for any call form that is not obvious from the signature. `llmtxt.txt` is only an index: put details in the package README, not there.

## Pre-commit hooks

Lefthook runs `golangci-lint`, `gofumpt`, and `go mod tidy` on staged files. Install once per clone:

```sh
lefthook install
```
