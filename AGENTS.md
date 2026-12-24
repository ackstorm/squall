# Squall

External GPU capacity for LLM model serving. A `Model` CR in Git is reconciled by Flux; a
controller provisions GPUs on demand through **dstack** (Vast.ai, AWS, DigitalOcean), wakes
them on the first request, and sleeps them when idle. Models are registered into **LiteLLM**
by an existing operator, not by us.

Two binaries, deliberately separate failure domains:

- **`squall-controller`** — reconciliation only: the 0↔1 replica flip, drain-first teardown
  via finalizer, orphan reconciliation, status.
- **`squall-proxy`** — the per-request data path: forward when Ready, block while waking,
  answer the wait contract truthfully when the deadline expires.

## Spec of record

`docs/specs/squall-spec-v0_18-RC.md` is **authoritative**.
Where the plan and the spec disagree, **the spec wins** — say so rather than silently
picking one. Every `F<n>` / `§<n>` / `AC<n>` / `PoC <n>` reference points into it.

Its §4 fact table is source-verified against dstack's own code, and several rows are marked
*measured (PoC 0-CPU)*. Treat those as measurements, not opinions.

Open work, ordered by risk: `docs/TODO.md`. Files in `docs/plans/` are finished plans, not
instructions.

## How to run anything — read before your first command

**The host does not have the right Go.** The project targets **Go 1.27.5**; the toolchain
lives in a container, reached through the wrapper:

```bash
./scripts/dev.sh go version          # -> go1.27.5 linux/amd64
./scripts/dev.sh make test-unit
./scripts/dev.sh make test-envtest
./scripts/dev.sh make qa-lint        # the lint target is qa-lint, NOT lint
./scripts/dev.sh bash                # interactive shell inside the toolchain
make help                            # host-side; self-documenting
```

Never call bare `go`, `kubebuilder`, `controller-gen` or `golangci-lint` on the host. `make`
targets that need the toolchain re-enter the container themselves, so `make test-unit` on the
host is fine.
Never set `DOCKER_BUILDKIT=0`: it is a hard parse error, not a degraded build.

Run `go mod tidy` last, after builds and lint: the image sets `GOFLAGS=-mod=mod`, so any build
can add lines to `go.sum`.

e2e runs on kind: `make e2e-full` (cluster up, then the suite; the cluster stays up),
`make e2e-run` to re-run, `make cluster-down` to tear down.

## Invariants that decide dozens of implementation coin-flips

> **An orphaned GPU must never happen**: a machine that keeps billing with nothing able to stop
> it. When a design choice trades orphan risk against anything else, orphan risk wins.

> **Wake may tolerate uncertainty; sleep must not.** Paying for a GPU a little longer is
> always preferable to terminating an active generation.

> **`0→1` fails open, `1→0` fails safe.** A wrong wake costs money; a wrong sleep kills a
> generation.

These supersede any older "replica-count changes are non-destructive" reading found in an
earlier spec revision in git history.

**Squall NEVER sends `force`** (F18, §5.2, AC13). This is enforced *by construction*:
`dstack.ApplyRequest` has no `Force` field, so there is nothing to set and nothing to
validate. The fake refuses force unconditionally so a caller that adds it fails a test
rather than a bill.

## The test phase split — enforced in three places, all needed

`make test-unit` must **never** need a control plane:

- `test/e2e/*.go` are behind `//go:build e2e`.
- `internal/controller/squall/suite_test.go`'s `TestMain` calls `flag.Parse()` and returns
  early under `-short`.
- Each envtest case itself calls `t.Skip` under `-short`.

Pure unit tests (e.g. `phase_test.go`) run under `test-unit` with no skip.

## Testing discipline — the failure mode this project keeps hitting

Three reviews in a row found **no code bug** but tests that pass for the wrong reason. Before
claiming a behaviour is covered, **mutate the implementation to break it and watch a test go
red.** A mutation that leaves the suite green is a finding, not a formality. See
`docs/references/testing-discipline.md`.

**The same applies to probing a live API**, where an error body read as data reports a false
"nothing is running, nothing is billing" (`docs/references/testing-discipline.md`):

- **Vast.ai: use `/api/v1/`.** `/api/v0/` answers `410`.
- **Assert the success shape before reading it.** `if not d.get("success") or "instances" not
  in d: raise`, never `.get(key, default)` on a response you have not proven is a success.
- **Check the HTTP status.** `curl -w '%{http_code}'`, and in Python let a non-2xx raise.
- **Treat "0" from an unchecked call as no evidence.**

## Batch the testing

- **Never test after every task.** Group the tasks that share a seam, then run one scoped
  package test over them. Full gates (`test-unit`, `test-envtest`, `qa-lint`) run once, at the
  end, and must be green before the work closes.
- **One mutation sweep at the end**, walking the test table, not one after each behaviour.
- **Choose review depth by risk**: full depth on novel, money- or safety-critical code, far less
  on what the spec already settled.

## Working in a shared tree

- Subagents get read-only git and a named, disjoint file tree each; the main session commits.
- Never `git add -A`: stage explicit paths.
- Never `git checkout -- <file>` or `git restore` in a dirty tree. Copy to a temp path and edit
  forward.

## Releasing

`VERSION` in the `Makefile`, `version` and `appVersion` in `deploy/helm/squall/Chart.yaml`, and
a `## [x.y.z]` section in `CHANGELOG.md` must agree; `make release-check` verifies it. Pushing a
`v*` tag publishes the images, the chart and the GitHub Release.

## MANDATORY reading

| Working on... | MUST read first |
|---|---|
| `internal/dstack`, or any dstack call | `docs/references/dstack-real-api.md`: the real REST API, probe model, Kubernetes backend and ManualScaler, read from upstream source |
| `internal/dstack` or `internal/controller/squall` | The `AGENTS.md` in that directory |
| Build, CI, the devtools image, the kind cluster | `docs/references/toolchain-and-traps.md` |
| Tests, or claiming coverage | `docs/references/testing-discipline.md` |
| A design change | `docs/references/decisions-and-open-items.md`: decisions taken (do not reopen) and items that need a human |
| `config/samples/` or GPU sizing | `docs/references/rtx6kpro-notes.md`: measured serving numbers |
| Deployment, the direct SSH path, runtime behaviour | `docs/operating.md` |
| Metrics or alerts | `docs/metrics.md` |

**The ledger**, `docs/references/deviations-and-findings.md`, holds every deviation, invention and
known hazard as `D<n>`. It is 291 KB: grep for the id, never read it whole. Append new findings
with the next free id and keep moving; never renumber or delete an entry. The evidence behind
D103-D128 is in `docs/reviews/2026-08-31-v01-branch-code-review.md`.
