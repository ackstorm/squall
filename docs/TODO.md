# TODO

Running list, ordered by risk. `D<n>` ids point into
`docs/references/deviations-and-findings.md`, which holds the evidence; this file is the order.
Finished items leave this file; the ledger and git history keep them.

Last reviewed: 2026-12-09, after 0.2.0. Every bug verified on 2026-12-08 (D199) shipped fixed in
0.2.0.

---

## Bugs

None known.

## Blocked upstream

- [ ] **dstack pod runs as root (D200).** The `dstackai/dstack` image installs its CLI under
      `/root` (mode 0700), so no other UID can start it. Reported with a tested two-line fix in
      dstackai/dstack#4604; the pod already drops every capability and privilege escalation.
- [ ] **Vast.ai and DigitalOcean orphan cleanup** waits on dstackai/dstack#4597 and #4598. When a
      dstack release ships them, bump dstack and fix the chart comment saying they are not covered.

## Accepted gaps (no squall fix)

- **dstack down = nothing can stop a run** (D196 (2)): `hardStop` is enforced by the dstack
  server, and pinned Models have none by design (alert-only `maxLifetime`).
- **A refused run is only alerted** (D193, D196 (3)): realistic population is pre-stamp runs.
- **Proxy auth is one shared token** (`proxy.auth.tokenSecret`): no per-caller identity. Callers
  are gateways (LiteLLM), which carry their own user auth.
- **A recreate restarts `provisioningTimeout`** (D151 (c)): each attempt gets the whole window, so
  a wake with recreates can pay for longer than it.

## After that

- [ ] **`dstack.enabled: false`** (D151 (b)) for clusters that already run dstack. Deferred by the
      owner; M-size, six templates.
- [ ] **Vast placement guarantees for long-running batch jobs.** Minimum host reliability and
      a rental window covering the workload plus margin; `NoCapacity` when none qualifies. First
      verify which Vast offer field dstack exposes; if dstack drops it, the change is upstream.
- [ ] **D96 — the unhealthy teardown can flap.** Watch; escalate only if observed.
- [ ] Per-run ephemeral SSH keys (today per installation).
- [ ] `EnsureSSHKey` fails open silently (verified 2026-12-09: no log line on any of its "" returns).
- [ ] KubeAI-style `nodeSelector` on the Kubernetes backend (idea only; see
      `docs/references/decisions-and-open-items.md`).
- [ ] Loki exporter; gateway completion for non-Vast topologies.
