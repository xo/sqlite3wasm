# Contributing to sqlite3wasm

Read these first:

- [`AGENTS.md`](AGENTS.md) holds the rules. It is written for a coding agent,
  and everything in it applies to a person. `CLAUDE.md` holds one line that
  imports it.
- [`docs/decisions/README.md`](docs/decisions/README.md) lists every decision
  with its status. Read the status before the decision.
- [`docs/BACKLOG.md`](docs/BACKLOG.md) lists the work that is not done and the
  questions that are open. Do not decide a question on your own. Ask the
  maintainers.

## Before you send a change

```bash
gofmt -l . && go vet ./... && CGO_ENABLED=0 go build ./... && GOOS=js GOARCH=wasm go vet ./... && go test -race -count=2 ./...
golangci-lint run ./... && GOOS=js GOARCH=wasm golangci-lint run ./...
(cd test && gofmt -l . && go vet ./... && go test -count=1 ./... && golangci-lint run ./...)
```

`gofmt -l .` must print nothing. The `test` directory is a module of its own,
and `./...` in the root does not reach it. Its tests need Chrome, and TinyGo
for one subtest. [`docs/TESTING.md`](docs/TESTING.md) has the details.

## What a change needs

- No cgo, and no dependency in the root beyond the standard library and
  wazero.
- A test in `driver_test.go`, so that it runs on wazero and in a browser.
- A new build of `wasm/sqlite3.wasm` if you changed `wasm/xo.c` or
  `wasm/build.sh`. [`docs/WASM.md`](docs/WASM.md) says how.
- Plain English in every document, comment and message. The skill is in
  `.agents/skills/simple-english`, and `TestProseIsSimpleEnglish` checks the
  rules a machine can check.
- A decision file when you choose between two ways. Give the reason and say
  what you rejected.

## The agent skills

The two skills are copies, and a link breaks on Windows. To install one again,
keep `--copy`. This example installs `simple-english`, and `skills-lock.json`
names the source of each skill:

```bash
npx skills@1.7.0 add AminBlg/SimpleEnglish --skill simple-english --agent codex claude-code --copy -y
```

`TestSkillsAreCopies` fails on a link, and when the two folders differ.
