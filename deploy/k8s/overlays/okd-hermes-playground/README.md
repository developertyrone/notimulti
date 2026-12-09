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
| Config | ConfigMap with placeholder providers, mounted read-only | PVC `notimulti-config` (100Mi) mounted read-write at `/app/configs`; an init container seeds it from the `notimulti-config` Secret on first use |
| Data | PVC | PVC, same storage class (`main-ssd`) |

`fsGroup` matters: the PVCs are chowned to that group, and the container joins it as a
supplemental group, so the arbitrary UID can write `/app/data/notifications.db` and
`/app/configs/*.json`.

## Config storage: the Secret is bootstrap-only

`/app/configs` is a writable PVC so the Settings UI and the provider write API can persist
changes. On every pod start an init container runs `cp -n /seed/* /app/configs/`, which means:

- **First boot on an empty PVC** — every file in the `notimulti-config` Secret is copied onto
  the volume (`api-keys.json` plus each provider JSON).
- **Every later boot** — existing files are left untouched (no-clobber), so pod restarts and
  redeployments never overwrite UI/API edits with stale Secret content.
- **Editing the Secret after first boot has no effect on the running configuration.** The
  files on the PVC are the source of truth. In particular, `api-keys.json` now lives on the
  volume, so key rotation is a file update on the PVC, not `oc edit secret`. See
  [Rotation](#rotation) and [Forcing a re-seed](#forcing-a-re-seed).

The PVC is not stored in git and is not backed up automatically. Back it up before deleting
it or making bulk changes — see [Inspecting and backing up the volume](#inspecting-and-backing-up-the-volume).

**First-run bootstrap is disabled here** (`CONFIG_AUTO_INIT=false` on the container).
Outside the cluster, a start with no `api-keys.json` generates one containing a fresh admin
key and prints that key once to stdout; with no limits file it also writes
`rate-limits.json`. In this overlay configuration is seeded from the Secret, and a missing
seed must be a visible failure — the pod serves gated requests with `503` — rather than a
healthy pod that quietly minted new credentials into its log. `cp -n` never overwrites an
existing file, so the same switch also keeps a re-seed from replacing UI edits.

## Deploy

```bash
export KUBECONFIG=/home/hermesagent/.hermes/secrets/okd-playground.kubeconfig

# 1. Bootstrap Config Secret — built from files, never inline values.
#    Only read by the seed init container on a fresh PVC; later Secret edits
#    have no effect. Keep the working files outside git.
#    api-keys.json:             {"keys":[{"id":"...","key":"nm_...","enabled":true}]}
#    telegram-alerts.json:      provider config, schema in ../../configmap.yaml
mkdir -p /tmp/notimulti-cfg && chmod 700 /tmp/notimulti-cfg
# ...write the two files with mode 600 here...
oc create secret generic notimulti-config -n hermes-playground \
  --from-file=api-keys.json --from-file=telegram-alerts.json \
  --dry-run=client -o yaml | oc apply -f -

# 2. Workload and both PVCs (manifests.yaml includes notimulti-config)
oc apply -f .

# 3. Verify — the init container must have seeded /app/configs
oc get pods -n hermes-playground -l app=notimulti
oc get pvc -n hermes-playground notimulti-config
oc exec -n hermes-playground deploy/notimulti -- ls -l /app/configs
oc get route notimulti -n hermes-playground -o jsonpath='{.spec.host}{"\n"}'
H=$(oc get route notimulti -n hermes-playground -o jsonpath='{.spec.host}')
curl -sk --resolve "$H:443:192.168.5.131" "https://$H/api/v1/health"
curl -sk --resolve "$H:443:192.168.5.131" -o /dev/null -w '%{http_code}\n' "https://$H/api/v1/providers"   # 401 expected
curl -sk --resolve "$H:443:192.168.5.131" -H "X-API-Key: <key>" "https://$H/api/v1/providers"              # 200 expected
```

## Rotation

### API keys

`api-keys.json` is copied into the PVC on first boot; after that the Secret copy is
irrelevant. The volume file is watched and reloaded in place, so no pod restart is
needed. This replaces the old `oc edit secret` flow:

```bash
POD=$(oc get pod -n hermes-playground -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

# Pull the current file, edit a local copy, push it back.
oc cp hermes-playground/"$POD":/app/configs/api-keys.json ./api-keys.json
chmod 600 ./api-keys.json
$EDITOR ./api-keys.json
oc cp ./api-keys.json hermes-playground/"$POD":/app/configs/api-keys.json

# The watcher reloads it; confirm the enabled-key count.
oc logs -n hermes-playground "$POD" | grep "API keys loaded"
```

Editing the bootstrap Secret has no effect on a volume that has already been seeded.

### Provider credentials

Use the Settings UI/API (the supported write path), or push an edited `<id>.json` onto the
volume the same way. The watcher reloads providers without a restart.

## Inspecting and backing up the volume

The volume holds one plain JSON file per provider plus `api-keys.json`. It survives pod
deletion; it does not survive PVC deletion.

```bash
POD=$(oc get pod -n hermes-playground -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

# List the files (does not print credentials).
oc exec -n hermes-playground "$POD" -- ls -l /app/configs

# Back up the whole volume to this machine (contains secrets — protect the copy).
mkdir -p ./notimulti-config-backup
oc rsync -n hermes-playground --strategy=tar \
  "$POD":/app/configs/ ./notimulti-config-backup/

# Restore one file after a mistake; the watcher reloads it.
oc cp ./notimulti-config-backup/telegram-alerts.json \
  hermes-playground/"$POD":/app/configs/telegram-alerts.json
```

Treat the backup with the same care as the Secret: it contains bot tokens and SMTP
passwords.

## Forcing a re-seed

Only the first boot on an empty PVC reads the Secret. To deliberately re-seed from the
Secret (disaster recovery, or after changing the bootstrap content), back up the volume
first if any volume-only edits matter, then:

```bash
POD=$(oc get pod -n hermes-playground -l app=notimulti -o jsonpath='{.items[0].metadata.name}')
oc scale deploy/notimulti -n hermes-playground --replicas=0
oc wait --for=delete "pod/$POD" -n hermes-playground --timeout=120s

# 1. Replace the PVC with a fresh claim.
oc delete pvc notimulti-config -n hermes-playground

# 2. Optionally update the Secret now — this becomes the seed content.
oc create secret generic notimulti-config -n hermes-playground \
  --from-file=api-keys.json --from-file=telegram-alerts.json \
  --dry-run=client -o yaml | oc apply -f -

# 3. Re-apply the manifests: recreates the PVC and scales the Deployment back to 1.
oc apply -f .
oc rollout status deploy/notimulti -n hermes-playground
oc exec -n hermes-playground deploy/notimulti -- ls -l /app/configs
```

Because the Deployment strategy is `Recreate`, the old pod is fully gone before a
replacement mounts the RWO volume; scaling down first avoids a multi-attach collision.

## Notes

- `oc apply` prints a PodSecurity warning if any restricted field is missing; treat it as the checklist, not noise.
- Route TLS is edge-terminated with `insecureEdgeTerminationPolicy: Redirect`; test from this VM with `-k` and `--resolve` because the ingress host is not in the VM's DNS.
- Do not commit secret values. This directory contains a template only.
