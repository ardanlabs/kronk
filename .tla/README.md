# TLA+ specs

Each directory here holds a small model of one piece of concurrent Go code,
written in [TLA+](https://lamport.azurewebsites.net/tla/tla.html). A model
lists the steps each goroutine can take and the rules that must always hold.
The TLC checker then tries every order in which those steps can interleave
and prints the exact sequence of steps that breaks a rule, if one exists.

A race test finds an interleaving only when the scheduler happens to produce
it. TLC finds it whenever it exists within the bounds of the model, which are
small on purpose: two or three clients, keys or slots.

**The checker proves the model, not the Go code.** A model is only useful
while it matches the code. When you change code that a spec models, change the
spec in the same pull request.

## What is modelled

| Directory   | Go code                                                              | Manual           |
| ----------- | -------------------------------------------------------------------- | ---------------- |
| `pool`      | `sdk/pool/engine`: acquire, reserve, load, evict, shutdown           | 20.5.2, 20.5.3   |
| `admission` | `sdk/kronk`: request admission and `Unload`                          | 20.5.3           |
| `batch`     | `sdk/kronk/model/batchgen_*.go`: queue, slots, delivery, stop        | 20.5.3, 20.5.4   |
| `batchseq`  | `sdk/kronk/model`: embedding, rerank and decision scheduling         | 20.5.5           |
| `imc`       | `sdk/kronk/model/caching_imc*.go`: session reservation, publication, rollback | 20.6.1  |
| `imcsystem` | `sdk/kronk/model`: the IMC System prefix pool                        | 20.6.1           |
| `bucky`     | `sdk/bucky`: handle lifecycle (`Bucky`) and one stream (`BuckyStream`) | 20.8.2         |
| `malina`    | `sdk/malina`: admission, workers, cancellation, `Unload`             | 20.8.2           |

The header comment of each `.tla` file names the Go functions it covers and
what it leaves out. Each action in a spec is one step the Go code takes
without another goroutine seeing a half-way state, and is named after the Go
function it stands for.

## Files in a directory

| File               | Purpose                                                                    | Run in CI |
| ------------------ | -------------------------------------------------------------------------- | --------- |
| `<Name>.tla`       | The model and its rules.                                                   |           |
| `MC<Name>.tla`     | Definitions only the checker needs (symmetry, constant values).            |           |
| `<Name>.cfg`       | Safety rules that must hold: "this never happens".                         | yes       |
| `<Name>Live*.cfg`  | Liveness rules that must hold: "this eventually happens". Smaller bounds.  | yes       |
| `<Name>Known.cfg`  | Rules the Go code breaks today, each with the trace that breaks it.        | must still fail |

A `Known.cfg` file is the list of open findings; a spec with none (`imc`)
has no such file. Most entries are defects. An
entry marked "by design" records a limit the code accepts on purpose.

## Running

Needs Java 11 or later. The script downloads the TLA+ tools jar once, at a
pinned version, and verifies its checksum.

```shell
make tla-check                 # every spec, about 8 minutes on 16 cores
make tla-check ARGS=pool       # one directory
make tla-check ARGS=PoolEngineLive   # one config, by name prefix
.tla/check.sh --known          # confirm every Known.cfg still fails
.tla/check.sh --known pool     # print the trace of the first broken pool rule
```

TLC stops at the first rule that fails. To see the trace of another rule in a
`Known.cfg`, comment out the rules above it.

## Reading a failure

TLC prints the broken rule, then numbered states. Each state names the action
that led to it (`<Load line 207 ...>`) and the value of every variable after
it. Read the action names top to bottom: they are the Go functions, in the
order that breaks the rule.

Then decide which side is wrong:

- **The Go code.** Fix it. Or, if it will not be fixed now, move the rule to
  `Known.cfg` with a comment giving the trace, and write a Go test that
  reproduces it (see below).
- **The spec.** It no longer matches the code. Update the action.

## When you fix a known rule

1. Change the spec to match the fixed code.
2. Move the rule from `<Name>Known.cfg` to `<Name>.cfg`.
3. Turn its Go reproduction into an ordinary regression test.

CI fails if a `Known.cfg` stops failing, so step 2 is not forgotten.

## Go reproductions

Some known rules have a Go test that reproduces the trace against the real
code: `sdk/pool/engine/known_issues_test.go` and
`sdk/kronk/known_issues_test.go`. These tests assert the correct behaviour, so
they fail today. They are skipped unless `KRONK_KNOWN_ISSUES=1` is set:

```shell
KRONK_KNOWN_ISSUES=1 go test -count=1 -run KnownIssue ./sdk/pool/engine
```

## Adding a spec

Add the directory, then add its runs to `RUNS` (and `KNOWN`) in `check.sh`,
its name to the matrix in `.github/workflows/tla.yml`, and the Go paths it
models to both `paths` lists in that workflow.
