#!/usr/bin/env bash
set -euo pipefail

base=(--set-string dstack.adminToken.value=test --set controller.env.dstackURL=http://dstack)
rendered="$(helm template squall deploy/helm/squall "${base[@]}")"

# The dstack pod: RuntimeDefault seccomp, no privilege escalation, no capabilities.
dstack="$(awk '/^kind: Deployment/{d=0} /^  name: dstack$/{d=1} d' <<<"${rendered}")"
grep -F 'type: RuntimeDefault' <<<"${dstack}" >/dev/null
for c in chown-data build-kubeconfig render-config dstack; do
  awk -v c="      - name: ${c}" '$0==c{p=1;next} p&&/^      - name: /{exit} p' <<<"${dstack}" \
    | grep -A3 'allowPrivilegeEscalation: false' | grep -F 'drop: ["ALL"]' >/dev/null \
    || { echo "dstack container ${c} is not hardened"; exit 1; }
done

# dstack runs as the image's uid 1000; only chown-data is root, with CHOWN alone.
grep -A3 '^      securityContext:$' <<<"${dstack}" | grep -Fx '        runAsUser: 1000' >/dev/null
grep -A3 '^      securityContext:$' <<<"${dstack}" | grep -Fx '        runAsNonRoot: true' >/dev/null
[[ "$(grep -c 'runAsUser: 0$' <<<"${dstack}")" -eq 1 ]]
awk '$0=="      - name: chown-data"{p=1;next} p&&/^      - name: /{exit} p' <<<"${dstack}" \
  | grep -Fx '            add: ["CHOWN"]' >/dev/null
grep -A1 -- '- name: data$' <<<"${dstack}" | grep -Fx '          mountPath: /home/dstack/.dstack/server' >/dev/null

# The controller's replica-key Role grants only what EnsureSSHKey uses.
role="$(awk '/^---/{d=0} /^  name: squall-controller-replica-key$/{d=1} d' <<<"${rendered}")"
grep -A1 'resourceNames: \["squall-replica-ssh-key"\]' <<<"${role}" | grep -Fx '    verbs: ["get"]' >/dev/null

# The proxy NetworkPolicy is opt-in, always admits the controller, and adds the given peers.
[[ "$(grep -Fc 'kind: NetworkPolicy' <<<"${rendered}" || true)" -eq 0 ]]
netpol="$(helm template squall deploy/helm/squall "${base[@]}" \
  --set proxy.networkPolicy.enabled=true \
  --set 'proxy.networkPolicy.from[0].namespaceSelector.matchLabels.kubernetes\.io/metadata\.name=litellm')"
policy="$(awk '/^kind: NetworkPolicy/{p=1} p&&/^---/{exit} p' <<<"${netpol}")"
grep -F 'control-plane: controller-manager' <<<"${policy}" >/dev/null
grep -F 'kubernetes.io/metadata.name: litellm' <<<"${policy}" >/dev/null
grep -F 'app.kubernetes.io/component: proxy' <<<"${policy}" >/dev/null

# Proxy auth: off by default; with a Secret name, the proxy reads its token from it.
[[ "$(grep -Fc 'SQUALL_PROXY_TOKEN' <<<"${rendered}" || true)" -eq 0 ]]
authed="$(helm template squall deploy/helm/squall "${base[@]}" --set proxy.auth.tokenSecret.name=squall-proxy-token)"
grep -A5 'name: SQUALL_PROXY_TOKEN' <<<"${authed}" | grep -F 'name: "squall-proxy-token"' >/dev/null
grep -A5 'name: SQUALL_PROXY_TOKEN' <<<"${authed}" | grep -F 'key: "token"' >/dev/null
