# appkit

Application development kit

[![Go Reference](https://pkg.go.dev/badge/github.com/hay-kot/appkit.svg)](https://pkg.go.dev/github.com/hay-kot/appkit)
[![CI](https://github.com/hay-kot/appkit/actions/workflows/pr.yml/badge.svg)](https://github.com/hay-kot/appkit/actions/workflows/pr.yml)
[![License](https://img.shields.io/github/license/hay-kot/appkit)](./LICENSE)

## Install

```bash
go get github.com/hay-kot/appkit
```

## Packages

| Package                                                                   | Import                                  | Description                                                         |
| ------------------------------------------------------------------------- | --------------------------------------- | ------------------------------------------------------------------- |
| [`concurrency`](./concurrency/README.md) | `github.com/hay-kot/appkit/concurrency` | Bounded-parallel work execution with first-error-wins semantics     |
| [`confkit`](./confkit/README.md)         | `github.com/hay-kot/appkit/confkit`     | Layered config loader for structs: defaults, files, env, and flags  |
| [`dockertest`](./dockertest/README.md)   | `github.com/hay-kot/appkit/dockertest`  | Zero-dependency Docker container harness for Go tests               |
| [`httpclient`](https://pkg.go.dev/github.com/hay-kot/appkit/httpclient)   | `github.com/hay-kot/appkit/httpclient`  | Context-first HTTP client with composable middleware                |
| [`mapx`](./mapx/README.md)               | `github.com/hay-kot/appkit/mapx`        | Generic mapping helpers for type conversion                         |
| [`plugs`](./plugs/README.md)             | `github.com/hay-kot/appkit/plugs`       | Service lifecycle manager with graceful shutdown                    |
| [`retry`](./retry/README.md)             | `github.com/hay-kot/appkit/retry`       | Context-aware retry with exponential, constant, or jittered backoff |
| [`secret`](./secret/README.md)           | `github.com/hay-kot/appkit/secret`      | Secret type that resolves from env, files, or custom sources        |
| [`stackerr`](./stackerr/README.md)       | `github.com/hay-kot/appkit/stackerr`    | Error wrapping with caller file, line, and function traces          |

## LLM Context

Each package has a README with the full guide and an `example_test.go` with runnable examples. [`llmtxt.txt`](./llmtxt.txt) is a short index of the packages for LLMs and coding agents, with links to those files.

To feed it directly into an agent's context from GitHub:

```bash
curl -sL https://raw.githubusercontent.com/hay-kot/appkit/main/llmtxt.txt
```

Or reference it in a CLAUDE.md / system prompt:

```markdown
Fetch and read https://raw.githubusercontent.com/hay-kot/appkit/main/llmtxt.txt for appkit API reference.
```
