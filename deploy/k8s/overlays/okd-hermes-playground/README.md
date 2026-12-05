# OKD overlay — hermes-playground (restricted SCC)

Why this overlay exists: the generic manifests in `deploy/k8s/` assume `runAsUser: 1000`, `fsGroup: 1000` and rely on the image's `/entrypoint.sh`, which `su-exec`s to that UID. Ty's OKD cluster enforces the **restricted-v2** SCC, which rejects that UID range and blocks `setgroups`. Applying the generic manifests there yields:

```
ReplicaSet ... is forbidden: unable to validate against any security context constraint:
  provider restricted-v2: .containers[0].runAsUser: Invalid value: 1000: must be in the ranges: [1000830000, 1000839999]
```

and, once the UID is fixed, `su-exec: setgroups(1000): Operation not permitted` in the container log.

This overlay is the shape that actually runs. It was verified live on `hermes-playground` at v1.0.17: pod Running, probes 200, Route serving, auth matrix passing, one real Telegram send recorded as `sent`. The manifest now pins the latest published release, v1.0.18.

## What differs from the generic manifests

| Concern | Generic | This overlay |
|---|---|---|
| Pod security context | `runAsUser/runAsGroup/fsGroup: 1000` | `runAsNonRoot: true`, `fsGroup: 1000830000` (namespace range), `seccompProfile: RuntimeDefault`; no explicit UID — OpenShift assigns one |
| Container security context | none | `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]` |
| Entrypoint | image default (`/entrypoint.sh`, su-exec) | `command: ["/app/server"]` — runs the binary directly as the assigned UID |
| Config | ConfigMap with placeholder providers | Secret (`<app>-config`) projected at `/app/configs`, created from local files |
| Data | PVC | PVC, same storage class (`main-ssd`) |

`fsGroup` matters: the PVC is chowned to that group, and the container joins it as a supplemental group, so the arbitrary UID can write `/app/data/notifications.db`.

## Deploy

```bash
export KUBECONFIG=/home/hermesagent/.hermes/secrets/okd-playground.kubeconfig

# 1. Config Secret — built from files, never inline values.
#    api-keys.json:             {"keys":[{"id":"...","key":"nm_...","enabled":true}]}
#    telegram-alerts.json:      provider config, schema in ../../configmap.yaml
mkdir -p /tmp/notimulti-cfg && chmod 700 /tmp/notimulti-cfg
# ...write the two files with mode 600 here...
oc create secret generic notimulti-config -n hermes-playground \
  --from-file=api-keys.json --from-file=telegram-alerts.json \
  --dry-run=client -o yaml | oc apply -f -

# 2. Workload
oc apply -f .

# 3. Verify
oc get pods -n hermes-playground -l app=notimulti
oc get route notimulti -n hermes-playground -o jsonpath='{.spec.host}{"\n"}'
H=$(oc get route notimulti -n hermes-playground -o jsonpath='{.spec.host}')
curl -sk --resolve "$H:443:192.168.5.131" "https://$H/api/v1/health"
curl -sk --resolve "$H:443:192.168.5.131" -o /dev/null -w '%{http_code}\n' "https://$H/api/v1/providers"   # 401 expected
curl -sk --resolve "$H:443:192.168.5.131" -H "X-API-Key: <key>" "https://$H/api/v1/providers"              # 200 expected
```

## Rotation

- **Keys**: edit `api-keys.json`, recreate the Secret (`oc create secret ... --dry-run=client -o yaml | oc apply -f -`), then `oc rollout restart deploy/notimulti`. The file is watched, but Secret volume updates are eventual and the app only sees a change when the projection updates; a restart is the deterministic path.
- **Provider credentials**: same procedure with `telegram-alerts.json`.

## Notes

- `oc apply` prints a PodSecurity warning if any restricted field is missing; treat it as the checklist, not noise.
- Route TLS is edge-terminated with `insecureEdgeTerminationPolicy: Redirect`; test from this VM with `-k` and `--resolve` because the ingress host is not in the VM's DNS.
- Do not commit secret values. This directory contains a template only.
