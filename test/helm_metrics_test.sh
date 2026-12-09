#!/usr/bin/env bash
set -euo pipefail

rendered="$(helm template squall deploy/helm/squall \
  --set-string dstack.adminToken.value=test \
  --set controller.env.dstackURL=http://dstack)"

grep -A2 -- '--metrics-bind-address=:8443' <<<"${rendered}" | grep -F -- '--metrics-secure=false' >/dev/null
grep -A2 'name: DSTACK_ENABLE_PROMETHEUS_METRICS' <<<"${rendered}" | grep -Fx '          value: "1"' >/dev/null
grep -F 'name: squall-controller-metrics' <<<"${rendered}" >/dev/null
[[ "$(grep -Fc 'kind: ServiceMonitor' <<<"${rendered}" || true)" -eq 0 ]]

monitored="$(helm template squall deploy/helm/squall \
  --set-string dstack.adminToken.value=test \
  --set controller.env.dstackURL=http://dstack \
  --set serviceMonitor.enabled=true)"

[[ "$(grep -Fc 'kind: ServiceMonitor' <<<"${monitored}")" -eq 3 ]]
grep -F 'name: squall-controller' <<<"${monitored}" >/dev/null
grep -F 'name: squall-proxy' <<<"${monitored}" >/dev/null
grep -F 'name: squall-dstack' <<<"${monitored}" >/dev/null
[[ "$(grep -Fc 'path: /metrics' <<<"${monitored}")" -eq 3 ]]

# Default (SQLite) install still gets the service-client timeout.
grep -A1 'name: DSTACK_SERVICE_CLIENT_TIMEOUT' <<<"${rendered}" | grep -Fx '          value: "600"' >/dev/null

# dstack deletes its own orphans on every install.
grep -A1 'name: DSTACK_SERVER_ORPHAN_CLEANUP_MODE' <<<"${rendered}" | grep -Fx '          value: delete' >/dev/null

# metricsBindAddress "0" disables metrics: no port, no flags.
off="$(helm template squall deploy/helm/squall \
  --set-string dstack.adminToken.value=test \
  --set controller.env.dstackURL=http://dstack \
  --set-string controller.metricsBindAddress=0)"
[[ "$(grep -Fc 'containerPort: 0' <<<"${off}" || true)" -eq 0 ]]
[[ "$(grep -Fc 'name: metrics' <<<"${off}" || true)" -eq 0 ]]
[[ "$(grep -Fc -- '--metrics-bind-address' <<<"${off}" || true)" -eq 0 ]]

# A host-qualified address takes its port from the last colon.
hostq="$(helm template squall deploy/helm/squall \
  --set-string dstack.adminToken.value=test \
  --set controller.env.dstackURL=http://dstack \
  --set-string controller.metricsBindAddress=127.0.0.1:8443)"
grep -F 'containerPort: 8443' <<<"${hostq}" >/dev/null
grep -Fx '    port: 8443' <<<"${hostq}" >/dev/null

# metricsSecure: the controller is scraped over HTTPS with a token; the scraper
# can be bound to squall-metrics-reader.
secure="$(helm template squall deploy/helm/squall \
  --set-string dstack.adminToken.value=test \
  --set controller.env.dstackURL=http://dstack \
  --set serviceMonitor.enabled=true \
  --set controller.metricsSecure=true \
  --set serviceMonitor.scraperServiceAccount.name=prometheus \
  --set serviceMonitor.scraperServiceAccount.namespace=monitoring)"
[[ "$(grep -Fc 'scheme: https' <<<"${secure}")" -eq 1 ]]
[[ "$(grep -c 'scheme: http$' <<<"${secure}")" -eq 2 ]]
grep -F 'bearerTokenFile: /var/run/secrets/kubernetes.io/serviceaccount/token' <<<"${secure}" >/dev/null
grep -A12 'kind: ClusterRoleBinding' <<<"${secure}" | grep -A3 'name: squall-metrics-reader' | grep -F 'kind: ClusterRole' >/dev/null
grep -B1 -F 'namespace: monitoring' <<<"${secure}" | grep -F 'name: prometheus' >/dev/null
[[ "$(grep -Fc 'scheme: https' <<<"${monitored}" || true)" -eq 0 ]]
