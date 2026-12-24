# Changelog

All notable changes to Squall are recorded here. Format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Squall is pre-1.0: the `Model` CRD's `v1alpha1` API may change between minor
versions, and a change that would be breaking after 1.0 is only a minor bump
here. Anything that can cost money or terminate a running generation is called
out explicitly, because that is the class of change worth reading twice.

## [Unreleased]

## [0.2.5] — 2026-12-24

### Fixed

- **`SquallModelCapacityWhileNotReady` no longer fires for every sleeping Model.** A slept run stays
  registered in dstack, and `squall_model_run_active` counted it as active, so the critical alert
  stayed on with no machine rented. The metric is now 1 only while the run wants a replica or dstack
  still has an unfinished job for it. A teardown that hangs after the sleep flip still fires: the
  controller keeps polling dstack until the last job finishes.

## [0.2.4] — 2026-12-21

### Security

- **The dstack pod runs as non-root**, as the `dstack` user (uid 1000) of dstack's image, with its
  data at `/home/dstack/.dstack/server`. A `chown-data` init container, root with only
  `CAP_CHOWN`, hands the data volume to that user on every start, so an existing volume written
  as root is taken over on upgrade with nothing to do.

## [0.2.3] — 2026-12-21

### Changed

- **dstack server 0.22.10 -> 0.22.12.** Orphan cleanup, which the chart runs in `delete` mode,
  now covers `vastai`, `digitalocean` and `amddevcloud`: dstack destroys machines it marked
  there and no longer tracks. Machines it did not mark, such as other dstack servers' or your
  own on the same account, are still never touched. On `digitalocean` and `amddevcloud` the API
  token needs the `tag` create and read scopes; without them droplets are created untagged and
  are not covered.

## [0.2.2] — 2026-12-16

### Security

- **Go 1.27.5 and `golang.org/x/net` v0.64.0.** `govulncheck` found six vulnerabilities the binaries
  could reach in Go 1.27.4's standard library, all denial of service by CPU or memory except one:
  `net/http` (trailers through `ReverseProxy`, IDNA processing, media type parsing, an HTTPS-proxy
  HTTP/2 connection pooled under the target's authority), `mime/multipart` and `encoding/json`.
  Two of them are also in `x/net` v0.63.0.

## [0.2.1] — 2026-12-09

**Upgrade: apply the CRD first** if you want version tags in `spec.image`; Helm never upgrades
`crds/`:

```sh
kubectl apply --server-side -f \
  https://github.com/ackstorm/squall/releases/download/v0.2.1/squall.ackstorm.ai_models.yaml
```

### Changed

- **dstack server 0.22.9 -> 0.22.10.** Adds the MassedCompute backend, with orphan cleanup, and a
  configurable `DSTACK_SERVER_JOB_DISCONNECTED_RETRY_TIMEOUT_SECONDS`. The Kubernetes backend now
  also reads its jump pod's ReplicaSet, which the chart already grants. Vast.ai and DigitalOcean
  orphan cleanup is still not covered (dstackai/dstack#4597, #4598).
- **`spec.image` accepts a version tag** (`vllm/vllm-openai:v0.34.0`) as well as a digest. A bare
  repository is still refused.

## [0.2.0] — 2026-12-09

**Upgrade: apply the CRD first.** Helm never upgrades `crds/`. Without the new CRD,
`spec.maxConcurrentRequests` is refused and `status.replica.instanceID` is dropped:

```sh
kubectl apply --server-side -f \
  https://github.com/ackstorm/squall/releases/download/v0.2.0/squall.ackstorm.ai_models.yaml
```

Nothing else changes on upgrade: proxy authentication, the NetworkPolicy and the concurrency
limit are all off until you set them.

### Security

- **Go 1.27.4 and current `golang.org/x/{crypto,net,text}`, gRPC and OpenTelemetry.** `govulncheck`
  found 21 vulnerabilities the binaries could reach. Among them, `x/crypto` v0.24.0 in the proxy's
  SSH path to the replica, and an `x/net` HTTP/2 infinite loop on its forward path. `make
  qa-security` now runs `govulncheck`, so the release gate fails on a reachable one.

### Added

- **Proxy authentication: `proxy.auth.tokenSecret`.** Name an existing Secret, and `/v1/*` answers
  401 unless the caller sends `Authorization: Bearer <token>`. Configure the same token as the
  `api_key` of squall's models in LiteLLM. `/healthz`, `/metrics` and the controller's activity
  query stay open. Off by default: an upgrade changes nothing until you set it.
- **`spec.maxConcurrentRequests`**: caps how many requests for a Model each proxy replica handles at
  once, held ones included; the rest get 429 with `Retry-After` (D94). Absent or 0: no limit.
- **`proxy.networkPolicy`** (off by default): a NetworkPolicy that admits only squall's controller
  and the peers you list in `proxy.networkPolicy.from` to the proxy.
- **`serviceMonitor.scraperServiceAccount`**: binds your Prometheus ServiceAccount to
  `squall-metrics-reader` for a secured controller metrics endpoint.
- **`status.replica.instanceID`**: the backend's id for the machine serving the replica.

### Fixed

- **The caller's `Authorization` header is never forwarded.** With no dstack token configured, it
  used to reach the upstream as is.
- **A Model that dies on its provisioning deadline says why.** The `Healthy` condition names the
  `provisioningTimeout` that passed and the last provisioning failure dstack reported (D151 (d)).
- **A Model no longer touches another Model's GPU when their run names collide.** Run names are
  `<namespace>-<name>`, so `ml/prod-qwen3` and `ml-prod/qwen3` share one dstack run. The second
  Model used to adopt the first one's run, could put it to sleep mid-generation, and deleting it
  stopped the other Model's GPU. Now a run stamped with another live Model's UID is left alone:
  the second Model reports `Schedulable=False` with reason `RunNameCollision` until renamed, and
  its deletion leaves the run running.
- **Two Models with the same name in different namespaces no longer share one route.** Requests
  carry the bare name, so `team-a/qwen` and `team-b/qwen` used to go to whichever was written
  last, merge their activity (one Model's failures could tear down the other's GPU) and 404 after
  either was deleted. Now the older Model owns the name; the newer one never wakes and reports
  `Schedulable=False` with reason `DuplicateModelName` until renamed.
- **The controller's ServiceMonitor scrapes over HTTPS when `controller.metricsSecure` is true.** It
  used `http` and got nothing.
- **The dstack pod runs with `RuntimeDefault` seccomp, no privilege escalation and no capabilities.**
  It still runs as root, because its data volume is root-owned.
- **The controller no longer holds an unused `update` on the replica SSH key Secret.**
- **A prerelease no longer moves the `:latest` image tags.**
- **`release-check` requires the version's CHANGELOG section,** so a release without notes fails
  before images and chart are pushed, not after.
- **gitleaks and trufflehog are pinned** to v8.30.1 and 3.100.1 in the security scans.
- **A held request answers at its `holdTimeout` even when a forward attempt hangs.** Attempts made
  during the hold ran inline in the wait loop with no deadline, so one that never answered carried
  the request up to `maxRequestDuration` (45m). They are now cut at the hold deadline unless they
  already have a response. Once the Model is Ready, attempts keep the request's own deadline,
  because a non-streaming generation sends no headers until it ends.
- **Waiting requests no longer queue behind a slow demand patch.** A request that finds a patch in
  flight for its Model goes on without waiting, and each patch times out after 10s.
- **A new replica on a reused `host:port` gets the direct SSH path.** Host keys were pinned by
  address, and marketplace hosts reuse addresses across rentals, so the new machine's key was refused
  until the proxy restarted. The traffic fell back to dstack's proxy. Pins are now per instance.
- **The test fake of dstack stores, echoes and compares the run's SSH key** like real dstack. It used
  to drop `ssh_key_pub`, so a sleep flip that forgot the key, which dstack refuses while the GPU
  keeps billing, passed every fake-backed test.

## [0.1.15] — 2026-11-26

### Changed

- **dstack server 0.22.6 -> 0.22.9.** Orphan cleanup now also covers the `kubernetes` backend.
  Vast.ai and DigitalOcean are still not covered.

### Fixed

- **The chart's RBAC for dstack's Kubernetes backend matches what dstack 0.22.7+ needs:** `get` and
  `create` on `apps/replicasets`, which dstack uses for its SSH jump pod, and `list` on pods,
  services and secrets for its orphan cleanup.

## [0.1.14] — 2026-11-26

### Changed

- **The bundled dstack server destroys its own orphaned machines** (`DSTACK_SERVER_ORPHAN_CLEANUP_MODE=delete`;
  dstack's default only reports them). It acts only on machines carrying dstack's own mark and no
  longer tracked; anything else on the account is left alone. Covered in dstack 0.22.6: AWS, GCP,
  Azure, RunPod, Nebius. **Not covered: Vast.ai and DigitalOcean**
  ([dstackai/dstack#4546](https://github.com/dstackai/dstack/issues/4546)).

## [0.1.13] — 2026-11-26

### Fixed

- **squall-proxy drains on SIGTERM.** It exited as soon as shutdown began, so every
  rollout or node drain cut the generations in flight. It now waits for them, up to
  `SQUALL_MAX_REQUEST_DURATION` or the pod's grace period, whichever ends first.
- **One failed probe no longer destroys a run that was Ready.** `provisioningTimeout`
  measures continuous unreadiness — since the wake, or since readiness was last lost —
  instead of the run's age. Before, any unready reading on a run older than the timeout
  stopped it, including under a live generation.
- **The dstack token is no longer sent to the rented host.** Requests forwarded straight
  to the replica over SSH carry no `Authorization` header.
- **`SquallModelCapacityWhileNotReady` can fire.** Its expression could never match, so
  billed capacity that was not serving raised no alert.
- **The orphan reaper sees every active run.** It read only the newest 100 runs of any
  status, so an older orphan could bill unseen. It now pages through every active run; a
  colleague's run with `max_duration: off` no longer fails the list.
- **A run always has a deadline.** If the controller died right after dstack created the
  GPU, the run was left with no provisioning deadline and no idle anchor. Any live run
  found without one now gets it on the next pass.
- **A proxy replica that fails readiness still counts as activity evidence**, so its
  in-flight generations block an idle sleep and a delete's drain.
- **A recreated run gets a fresh provisioning deadline** instead of inheriting the dead
  run's and being stopped on the next pass.
- **A pinned Model is re-evaluated on a timer**, so a dead run is noticed without waiting
  for an unrelated event.
- **A 4xx from the engine is not a replica failure.** Only 5xx counts toward the
  unhealthy teardown; malformed or rate-limited requests cannot condemn a healthy GPU.
- **Chart:** `dstack.serviceClientTimeoutSeconds` applies to every install, not only with
  an external Postgres; `controller.metricsBindAddress: "0"` renders a valid Deployment,
  and a host-qualified address keeps its port.
- **README:** the quickstart Model uses an image digest, which the CRD requires.

### Added

- **`Ready` status condition** on a Model: True while its run is up and Ready. Its
  transition time is what the provisioning deadline is measured from.
- **Orphan reaper health.** `squall_reaper_last_success_timestamp_seconds` and the critical
  alert `SquallReaperStale` fire when orphan detection stops working;
  `squall_reaper_refused_runs` and the warning alert `SquallReaperRefusedRuns` report a
  run no Model claims that squall will not stop on its own.

## [0.1.12] — 2026-11-26

### Added

- **The controller and proxy images are published for linux/amd64 and linux/arm64.**
  Squall now runs on arm64 nodes (e.g. AWS Graviton). No code or behaviour change.

## [0.1.11] — 2026-11-02

### Changed

- **Binaries are built with Go 1.27.3** (was 1.26.6). No Squall code or behaviour change;
  the developer toolchain moves with it, including golangci-lint v2 with the v1 rule set kept.

## [0.1.10] — 2026-11-01

### Changed

- **The chart now runs dstack server 0.22.6** (was 0.21.3). No Squall code change was
  needed; the e2e suite passes unchanged. It also brings upstream fixes for server hangs
  that could leave cloud instances running untracked (0.22.3).

  **`spec.hardStop` now actually fires on the Kubernetes backend.** dstack 0.22.0 enforces
  `max_duration` on the server ([dstackai/dstack#4259](https://github.com/dstackai/dstack/issues/4259)),
  terminating the job at its limit plus a 2-minute grace, so `hardStop: 24h` stops a run at
  about 24h02m. Before, the runner signalled the wrapper shell and the workload survived.
  **Upgrade note:** a job already running when the dstack server is upgraded stays
  unenforced until it is recreated — recreate awake runs after rolling this out.

### Fixed

- **A Model waking or recreating is now re-checked every 15s.** dstack is not a
  Kubernetes object, so nothing re-enqueued a Model when its run died. A pinned Model whose
  run failed with no capacity sat `Waking` on the dead run indefinitely, never retrying, and
  `provisioningTimeout` was never enforced for it. Expect one extra dstack `Get` per
  waking Model every 15s.
- **The no-capacity retry backoff now paces every recreate, not every other one.** Each
  failure was judged against the previous run's timestamp, so half the recreates went out
  immediately ([#4](https://github.com/ackstorm/squall/issues/4)).
- **`SquallModelExceededMaxLifetime` no longer fires for idle on-demand Models.**
  `squall_model_age_seconds` counted time asleep because the run id survives the sleep
  flip; it now measures the current wake only ([#23](https://github.com/ackstorm/squall/issues/23)).

## [0.1.9] — 2026-10-29

### Added

- **Optional Grafana dashboard in the chart.** `dashboards.enabled: true` ships
  `dashboards/squall.json` as a ConfigMap for the kube-prometheus-stack Grafana sidecar,
  with `dashboards.folder` for the `grafana_folder` annotation. Off by default. It reads the
  series the ServiceMonitors produce, scoped to Squall's own scrape jobs, and filters
  Models by `exported_namespace` (see `docs/metrics.md`).

## [0.1.8] — 2026-09-07

### Changed

- **`spec.idleTimeout`'s default moves from `5m` to `15m`.** Only Models that omit the
  field are affected; an explicit value is untouched. A five-minute budget spends most of
  every wake re-provisioning — cold starts on real backends are measured in minutes
  (~2m12s on Vast.ai, ~10m once weights load), so the old default paid for a machine that
  spent much of its life coming up.

  **The second-order effect is the one to check.** `spec.uncontrolledTimeout` — the bound
  on how long capacity may stay up while squall cannot see idle evidence — defaults to
  `min(4 × idleTimeout + 15m, 2h)`. A Model that sets *neither* field therefore moves from
  a 35-minute uncontrolled deadline to a 75-minute one. Still bounded and still under the
  two-hour cap, but it is a real loosening of a money bound, and it happens to manifests
  nobody edited. Set `uncontrolledTimeout` explicitly if you were relying on the old
  derived value.

- **The CRD now says which fields apply in which mode.** `spec.idleTimeout`,
  `spec.uncontrolledTimeout` and `spec.hardStop` behave differently under `minReplicas: 1`,
  and until now nothing said so where an operator would look. Read them with
  `kubectl explain model.spec.idleTimeout` and friends.

  The scoping is narrower than it sounds, and the docs say so rather than rounding it off:
  `uncontrolledTimeout` and `hardStop` are genuinely ignored when `minReplicas: 1`, but
  `idleTimeout` is not — only its *sleep* behaviour is on-demand-only. It is still read in
  both modes as the staleness bound on readiness evidence and as `squall-proxy`'s
  demand-refresh cadence.

  No schema change, no field moved or renamed. A `spec.mode` + `spec.onDemand` block was
  designed and rejected: it would have asserted that `idleTimeout` is on-demand-only, which
  the code does not do.

- **`spec.idleTimeout` now has an enforced floor of one minute.** It is also the demand
  annotation's TTL, so a shorter value could leave an on-demand Model permanently
  unwakeable with no error, no event and no condition. A Model below the floor now
  reports `Schedulable=False` with the reason in `status.conditions` and is not
  provisioned. There is no admission webhook, so this cannot refuse a `kubectl apply` or
  fail a GitOps sync — but a Model running today with, say, `idleTimeout: 10s` will stop
  waking after this upgrade. Raise it to at least `1m`.

## [0.1.7] — 2026-09-05

### BREAKING

- `spec.fleet` is removed and `spec.scaleDownDelaySeconds` is renamed to
  `spec.idleTimeout`, now written as a duration (`5m`, not `300`).

  **Upgrade order — apply the CRD FIRST, then rewrite your Models:**

  ```sh
  # 1. Helm NEVER upgrades CRDs from crds/ (it installs them once, on
  #    install), so the new schema has to be applied by hand — a chart
  #    upgrade alone reports success and changes nothing. Ledger D160.
  kubectl apply --server-side -f deploy/helm/squall/crds/squall.ackstorm.ai_models.yaml
  # 2. Only now can a Model without spec.fleet be accepted: the 0.1.6 CRD
  #    lists `fleet` in its required fields, so rewriting first fails.
  kubectl apply -f your-models.yaml
  ```

  **Then rewrite every Model.** Kubernetes prunes unknown fields, so an
  unmodified manifest applies without error and silently takes
  `idleTimeout`'s 5m default — a Model that had
  `scaleDownDelaySeconds: 600` goes from a 10-minute idle window to a
  5-minute one with no warning.
- Squall now always asks dstack for `idle_duration: 0`. There is no warm
  pool on any backend, so every wake is a full cold start and `holdTimeout`
  must cover one.
- `spec.idleTimeout` and `spec.provisioningTimeout` are now rejected at
  zero. `idleTimeout` doubles as the demand annotation's TTL, so a zero
  expires demand the instant squall-proxy writes it and the Model can never
  wake; `provisioningTimeout` is the only bound on a run that never reaches
  Ready, and a non-positive value silently disables it.

  **Picking a value: the floor is not zero.** Because `idleTimeout` is also
  the demand TTL, any value shorter than the controller's idle requeue
  interval (`SQUALL_IDLE_REQUEUE_INTERVAL`, 15s by default) leaves a Model
  unwakeable for the same reason a zero does — the demand stamp expires
  before the controller next evaluates the Model, and the request 503s along
  with every retry. Validation rejects only the unambiguous zero. Keep
  `idleTimeout` comfortably above the requeue interval; the `5m` default is
  20x it. README's "Choosing `idleTimeout`" covers the cost/latency trade and
  the measurements behind this (ledger D171).

### Changed

- The validation warning about a warm window that a backend cannot honour
  is replaced by one on `holdTimeout < provisioningTimeout / 2`. With no
  warm pool anywhere, there is no per-backend warm window left to warn
  about — the question is now only whether a hold is long enough to cover
  a full cold start, or will answer 503 to the request that triggered the
  wake. It is a heuristic, not a rule, and it names the values it used.

## [0.1.6] — 2026-09-04

### Fixed

- **The warm-window warning no longer counts `fleet.idleDuration` on backends that
  cannot hold a warm pool.** dstack only honours an idle window when its `dockerized`
  flag is true, which is false on **Vast.ai, Kubernetes and RunPod** (D158). The
  validation warning added them anyway, so a live Vast.ai Model was told its warm
  window was 15m when it was really 5m — and its demand anchor then expired **14
  minutes before** the GPU it was holding open finished provisioning. One
  non-dockerized backend in `placement.backends` is now enough to discount
  `idleDuration` entirely; the warning names which formula it used. Ledger D158.
- **`NoCapacity` no longer retries flat out.** A Model the backend cannot satisfy
  minted a fresh dstack run every 15-20 seconds indefinitely — measured on Vast.ai,
  where every attempt is one the provider may charge for. Recreates are now paced by
  a 1-minute backoff after a failure dstack itself diagnosed as no capacity,
  insufficient credit, or rate limiting. A wake still **fails open**: the pacing never
  abandons the retry, and `hardStop`-fired runs are never paced. Ledger D163.
- The `hardStop is disabled` warning no longer implies that enabling it gives you a
  dead-man's switch — on the Kubernetes backend it does not fire at all (D161).

- **Corrected a claim made for `spec.hardStop` in 0.1.5.** The release notes
  called it "the only bound that still holds when squall-controller is dead".
  A live end-to-end test has since seen a replica run **104 minutes against
  `max_duration: 3600`** without being terminated, with dstack's own runner
  API still reporting `state: running` and an empty `termination_reason` —
  on the Kubernetes backend, with the value confirmed present in the job spec
  and in the runner's submit body. **Do not rely on `hardStop` as a
  dead-man's switch until it has been observed to fire.** It stays wired and
  defaulted; only the claim changes. Ledger D161.
- Documented that `hardStop` bounds **one continuous job submission**, not a
  Model's cumulative awake time. Each sleep/wake cycle mints a new dstack job
  submission with a fresh clock, so a Model that flips regularly never
  approaches it. Correct for the runaway it targets, wrong as a spend cap.

### Documentation

- Corrected what `fleet.idleDuration` actually does per backend. dstack gates
  idle release on an internal `dockerized` flag: on **Vast.ai and Kubernetes**
  it is false, dstack forces the idle window to zero and never reads the
  value, so the field is inert there and the instance is released on the first
  pass after the job stops. The 3-day default this project calls "the single
  most expensive footgun" binds on VM backends only. The consequence worth
  knowing: **there is no warm pool on Vast** — every wake is a full cold
  provision, so `holdTimeout` has to cover one. Source-verified against the
  deployed 0.21.2, not measured. Ledger D158, spec F21b,
  `docs/references/dstack-real-api.md` §9.9. The CRD field description changed
  with it; the field stays required, because it does bind on VM backends and
  the chart cannot know which backend a fleet will draw from.

## [0.1.5] — 2026-09-03

The idle-capacity release. Every change here exists to answer one question:
can a GPU squall started keep running with nobody using it? Read the two
**Changed** entries before upgrading — one of them fails the chart render
until you edit your values, deliberately.

### Fixed

- **Money, the big one:** `spec.fleet.idleDuration` now actually reaches
  dstack, on the run configuration for every apply and on every fleet squall
  creates. Until now the field was required by the CRD and then dropped
  before the wire, so once a Model went `Asleep` the rented instance lived
  for whatever the fleet said — which for the chart's own fleets was dstack's
  default of **three days**. Flipping replicas to zero stops the job; only
  `idle_duration` stops the machine (F21).
- **Money:** the sleep flip now re-sends the durations the running dstack run
  was created with rather than the Model's current ones. dstack refuses an
  apply against an active run whose spec differs in anything but the replica
  count, and squall recovers from that refusal only on the wake path, so
  without this any run created before the fix above would have been refused
  on its way to sleep and stayed awake indefinitely.

### Added

- **`spec.hardStop`** (default `24h`), a dead-man's switch for on-demand
  Models. It is sent to dstack as the run's `max_duration` and enforced by
  the runner inside the container, so it is the only bound that still holds
  when squall-controller is dead — every other path to zero replicas runs
  inside that one process. Verified against dstack 0.21.2 to terminate the
  job without submitting a replacement. Pinned Models (`minReplicas: 1`) are
  unaffected: there a hard stop would be a scheduled outage, and `maxLifetime`
  remains the alert-only instrument for them. Must be at least `1h` and never
  shorter than the uncontrolled deadline; `0` disables it and warns.
  **A `hardStop` that fires is an incident** — it means nothing else acted for
  the whole window — and it alerts as `SquallModelHardStopFired`.
- **A ceiling on every proxied request** (`proxy.env.maxRequestDuration`,
  default `45m`). **This can terminate a generation**, which is why it is
  generous by default: set it above your longest `holdTimeout` plus a real
  generation. It exists because in-flight requests are what block
  scale-to-zero, so a request that never finished — a client that stops
  reading, an engine that hangs — kept a GPU awake with no other guardian
  able to see it.
- `squall_model_idle_seconds` and `squall_model_scale_down_delay_seconds`,
  plus three alerts: `SquallModelIdleButAwake` (live capacity idle past three
  times its own window, so the sleep guardian is not firing),
  `SquallControllerAbsent` (nothing has scraped the controller for 10m, which
  also means every other squall alert is silently evaluating to nothing) and
  `SquallModelHardStopFired`. All behind `prometheusRule.enabled`.

### Changed

- **`dstack.fleets[].idleDuration` is now REQUIRED and the chart render fails
  without it.** This is deliberate rather than defaulted: dstack's own default
  is three days, so a silently-omitted value is the most expensive mistake
  available here. Add it to every entry in `dstack.fleets` before upgrading.
- **`spec.uncontrolledTimeout: 0` no longer disables the deadline.** It is
  rejected on the wake path and read as "use the default" for a Model already
  awake, and explicit values are capped at `24h`. There is no longer any way
  to configure unbounded capacity that squall cannot observe.
- `controller.replicas` now defaults to `2`. Leader election was already on,
  so the standby actuates nothing until it holds the lease.

## [0.1.4] — 2026-09-02

### Added

- The chart now ships the Prometheus alert rules, behind
  `prometheusRule.enabled` (off by default; needs the Prometheus Operator
  CRDs). `spec.maxLifetime` is ALERT-ONLY by design — nothing in the
  controller stops a Model that never goes idle — so until now a chart-only
  install had no ceiling of any kind: the rules existed solely in
  `config/prometheus/rules.yaml`, which nothing installed.
- Three alerts for guardrails the controller deliberately does not enforce:
  `SquallModelProvisioningRetryLoop` (a wake that never lands is destroyed at
  `provisioningTimeout`, but demand re-arms the next one and each attempt
  rents a machine until the deadline), `SquallModelUncontrolledApproachingDeadline`
  (fires at half the deadline, so a proxy outage is visible before the
  uncontrolled flip acts on it) and `SquallModelCapacityWhileNotReady`
  (a run is active while the Model cannot serve — capacity that still bills).
- `make helm-sync` now syncs the rules into the chart, so the shipped alerts
  cannot drift from the ones `config/prometheus/rules.yaml` declares.

## [0.1.3] — 2026-09-02

### Added

- Added bounded lifecycle and provisioning metrics to the controller, request
  health metrics to the proxy, enabled bundled dstack metrics, and optional
  Prometheus Operator `ServiceMonitor` resources.

### Changed

- `dstack.adminToken` now uses Kubernetes' native `value`/`valueFrom` shape;
  existing scalar values must move to `dstack.adminToken.value`.
- Updated the bundled dstack server from 0.21.2 to 0.21.3.
- Reordered the Model's default printer columns to Backend, Engine, Run,
  Phase, Schedulable, Fleet, Age.
- Documented the operator/backend and Model placement policy boundary for
  Vast.ai, including canonical regions, Community Cloud and Secret-backed
  credentials.

### Fixed

- Terminal dstack provisioning failures now remain visible on the Model's
  `Provisioning` condition, including credit, capacity and rate-limit causes,
  until a replacement reaches Ready.

## [0.1.2] — 2026-09-02

### Changed

- The bundled Kubernetes backend now places dstack run pods and its SSH jump
  in namespace `squall` by default instead of `squall-runs`. Scale Models down
  before upgrading an existing installation because the old namespace is
  removed by Helm.

## [0.1.1] — 2026-09-02

### Added

- The chart exposes the controller metrics endpoint by default.
- Added measured deployment notes for Qwen3.8-27B and an unverified
  GLM-5.3-Flash four-GPU sample.

### Changed

- Removed unused Kubebuilder/Kustomize deployment scaffolding; Helm remains
  the deployment path.
- Reworked the README around the supported install and operating workflow.

### Fixed

- Fresh bundled-dstack installs now reuse `dstack.adminToken` for Squall's
  dstack clients, wire scale-to-zero to the chart-managed proxy Service, and
  discover the SSH jump NodePort host through the Downward API instead of
  requiring a node IP in values.
- Unschedulable requests still signal demand, allowing a changed Model to be
  reconsidered, while retaining the immediate response contract.
- A request held during wake now advances the idle anchor when it completes,
  preventing premature scale-down.
- `status.fleet` no longer invents an auto-fleet name when an existing fleet
  is the one admitting the backend.
- Corrected the quickstart namespace, public-artifact guidance, warm-window
  values, and Model resource schema example.

## [0.1.0] — 2026-09-01

First tagged release. Everything below is the initial implementation rather
than a change against a predecessor, so only the decisions a reader needs in
order to run this safely are listed.

### Added

- `Model` CRD (`squall.ackstorm.ai/v1alpha1`) — declarative GPU capacity that
  sleeps at zero replicas and wakes on the first request.
- `squall-controller` — the reconciliation half: the 0↔1 replica flip,
  drain-first teardown via finalizer, orphan reaping, status and conditions.
- `squall-proxy` — the per-request data path: forward when Ready, hold while
  waking, and answer the wait contract truthfully when the deadline expires.
- Direct replica access over an SSH tunnel, with fallback to dstack's service
  proxy when no tunnel is available.
- Unhealthy-replica teardown: a replica taking traffic and delivering no 2xx
  for `spec.health.unhealthyAfter`, across at least
  `spec.health.failureThreshold` consecutive failures, is scaled to zero and
  reported on the `Healthy` condition.
- Served-model verification (`ServedModelVerified`): the replica is asked what
  it actually serves, because a green probe proves an HTTP server answered,
  not which model answered it.
- `spec.provisioningTimeout` is enforced: a wake that never reaches Ready is
  destroyed, alarmed and marked `Dead` — not `Asleep`, because the run never
  became usable and the next attempt must mint a fresh one.
- `spec.uncontrolledTimeout` and the `squall_model_uncontrolled_seconds`
  metric: capacity that is up while squall cannot see whether it is idle is
  alarmed, and torn down at the deadline. Defaults to
  `min(4 x scaleDownDelaySeconds + 15m, 2h)`; an explicit value is not capped,
  and `0` opts out.
- `status.fleet` — one entry per declared backend, each reporting
  `Admitting` / `Created` / `Unfleeted` / `Unconfigured`, with a `Fleet`
  printer column. A dstack error publishes no mirror at all rather than a
  half-built one that would read as fact.

### Operational notes

- **A dstack run is named `<namespace>-<name>`.** A dstack run name is global
  to the dstack server while a `Model` is namespaced, so keying the run on the
  bare name let two namespaces drive one run. The name is recorded in
  `status.runName` rather than recomputed, so a future change to the naming
  cannot orphan runs that already exist.
- **Squall never sends dstack's `force` flag.** Enforced by construction:
  `dstack.ApplyRequest` has no such field.
- **`0→1` fails open, `1→0` fails safe.** A wrong wake costs money; a wrong
  sleep kills a generation. Every ambiguity is resolved in that direction.
- `fleet.idleDuration` is required and has no default: dstack's own default is
  three days, which is not a safe fallback for rented GPUs.

### Known limitations

- **`squall-proxy` performs no authentication.** Any client that can reach it
  can wake capacity and spend money. Deploy it on a trusted network only, and
  do not expose it publicly without putting an authenticating gateway in
  front. This is the constraint the rest of this list assumes.
- No admission control on the Ready path: once a Model is Ready the proxy
  forwards unlimited concurrency into whatever capacity exists. Per-stream
  throughput, not squall, is what a caller feels under load.
- The unhealthy teardown can flap: a Model broken by configuration rather than
  by machine re-wakes on the next request.
- `status.forwardModel` is only written when served-model verification runs,
  so a Model verified before upgrading keeps it empty until its run generation
  is replaced. Empty means "do not rewrite", which is the safe direction.

[Unreleased]: https://github.com/ackstorm/squall/compare/v0.2.5...HEAD
[0.2.5]: https://github.com/ackstorm/squall/compare/v0.2.4...v0.2.5
[0.2.4]: https://github.com/ackstorm/squall/compare/v0.2.3...v0.2.4
[0.2.3]: https://github.com/ackstorm/squall/compare/v0.2.2...v0.2.3
[0.2.2]: https://github.com/ackstorm/squall/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/ackstorm/squall/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/ackstorm/squall/compare/v0.1.15...v0.2.0
[0.1.15]: https://github.com/ackstorm/squall/compare/v0.1.14...v0.1.15
[0.1.14]: https://github.com/ackstorm/squall/compare/v0.1.13...v0.1.14
[0.1.13]: https://github.com/ackstorm/squall/compare/v0.1.12...v0.1.13
[0.1.12]: https://github.com/ackstorm/squall/compare/v0.1.11...v0.1.12
[0.1.11]: https://github.com/ackstorm/squall/compare/v0.1.10...v0.1.11
[0.1.10]: https://github.com/ackstorm/squall/compare/v0.1.9...v0.1.10
[0.1.9]: https://github.com/ackstorm/squall/compare/v0.1.8...v0.1.9
[0.1.8]: https://github.com/ackstorm/squall/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/ackstorm/squall/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/ackstorm/squall/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/ackstorm/squall/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/ackstorm/squall/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/ackstorm/squall/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/ackstorm/squall/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/ackstorm/squall/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/ackstorm/squall/releases/tag/v0.1.0
