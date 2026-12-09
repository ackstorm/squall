# TODO

Running list, ordered by risk. `D<n>` ids point into
`docs/references/deviations-and-findings.md`, which holds the evidence; this file is the order.
Finished items leave this file; the ledger and git history keep them.

Last reviewed: 2026-12-08 (every item under "Bugs" verified against the code at `be5db6a`, D199).

---

## Bugs

### Can stop or misroute a working GPU

- [ ] **Run-name collision (D199 (1), reopens D109).** `a/b-c` and `a-b/c` both become dstack run
      `a-b-c`. The second Model adopts the first one's run, sleeps it mid-generation after its own
      idle timeout, and deleting it stops the other Model's run. Fix: make `dstackRunName`
      injective (e.g. a short hash of `ns/name`); `status.runName` pins existing runs, so no
      migration. ~10 lines + test.
- [ ] **Same model name in two namespaces (D199 (2)).** The proxy cache and activity are keyed by
      bare name: requests go to whichever Model was written last, 404 after one is deleted, and
      activity and failure counts merge (one Model's failures can tear down the other's healthy
      GPU). Requests carry no namespace, so refuse the duplicate: proxy keeps the oldest per name,
      controller sets a condition on the newcomer. ~40 lines.

### Security

- [ ] **The proxy is open to the whole cluster (D199 chart).** No authentication and no
      NetworkPolicy: any pod can wake a paid GPU, and on the dstack route the proxy adds squall's
      own dstack token. Proxy auth is the fix; a NetworkPolicy (~40 lines) is the cheap second
      layer and only works where the CNI enforces it.
- [ ] **dstack pod has no `securityContext`.** Cheap part (~12 lines): `seccompProfile`,
      `allowPrivilegeEscalation: false`, `drop: [ALL]` on its three containers. Non-root is a
      separate change (data PVC is root-owned).

### Request path

- [ ] **A held forward attempt has no per-attempt timeout (D199 (3)).** One hung attempt carries
      the request past the wait contract, up to 45m. Cancel the attempt at the hold deadline
      unless it has committed. ~15 lines.
- [ ] **Demand lock held across the Kubernetes patch (D199 (4)).** Waiting requests of one model
      serialize behind a slow API server. Skip if a patch is in flight, plus a patch timeout.
      ~5 lines.
- [ ] **Pinned SSH host keys are never evicted (D199 (5)).** A new replica on a reused
      `host:port` silently loses the direct path until the proxy restarts. Needs a replica
      identity to key the pin. ~20 lines.

### Chart and release

- [ ] Prerelease tags move `:latest` (~4 lines, Makefile).
- [ ] The CHANGELOG check runs after images and chart are pushed; move it into `release-check`
      (~5 lines).
- [ ] gitleaks and trufflehog images on `:latest`; pin version tags (4 spots).
- [ ] `govulncheck` installed but never run; add to `_qa-security` (first run may need triage).
- [ ] ServiceMonitor uses `scheme: http` when `metricsSecure` is true (latent: default is
      false). ~8 lines plus a scraper RoleBinding value.
- [ ] Chart RBAC grants an unused `update` on the replica-key Secret; nothing checks
      `config/rbac/role.yaml` against the chart.

### Test gaps and stale text

- [ ] The fake drops `ssh_key_pub`, so a D115-shaped regression passes every fake-backed test.
- [ ] `internal/dstack/client.go` documents ListRuns as one page; it pages since D192.
- [ ] `phase.go` comments D167 still describe pre-single-idle-window behaviour.

---

## Accepted gaps (no squall fix)

- **dstack down = nothing can stop a run** (D196 (2)): `hardStop` is enforced by the dstack
  server, and pinned Models have none by design (alert-only `maxLifetime`).
- **A refused run is only alerted** (D193, D196 (3)): realistic population is pre-stamp runs.
- **Vast.ai and DigitalOcean orphan cleanup** waits on dstackai/dstack#4597 and #4598. When a
  dstack release ships them, bump dstack and fix the chart comment saying they are not covered.

## Decisions owed

- [ ] **D94 — no admission control on the Ready path.** Per-model concurrency ceiling, or
      documented as the caller's job.
- [ ] **D151 (b)-(d)** — `dstack.enabled: false` toggle; is a recreate a new wake for
      `provisioningTimeout`; empty message on `Dead`.

## After that

- [ ] **Vast placement guarantees for long-running batch jobs.** Minimum host reliability and
      a rental window covering the workload plus margin; `NoCapacity` when none qualifies. First
      verify which Vast offer field dstack exposes; if dstack drops it, the change is upstream.
- [ ] **D96 — the unhealthy teardown can flap.** Watch; escalate only if observed.
- [ ] Per-run ephemeral SSH keys (today per installation).
- [ ] `EnsureSSHKey` fails open silently; needs a log line (not re-verified 2026-12-08).
- [ ] KubeAI-style `nodeSelector` on the Kubernetes backend (idea only; see
      `docs/references/decisions-and-open-items.md`).
- [ ] Loki exporter; gateway completion for non-Vast topologies.
