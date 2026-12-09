# Runbook — recovering the configuration volume

> Applies to the OKD overlay in `deploy/k8s/overlays/okd-hermes-playground`, where
> `CONFIG_DIR=/app/configs` is the `notimulti-config` PVC. The legacy generic
> manifests in `deploy/k8s/` still mount a read-only ConfigMap and are not covered
> here (see [Read-only deployments](#read-only-deployments) at the end).

## The short version

Configuration lives on the `notimulti-config` PersistentVolumeClaim, not in the
Kubernetes Secret. The `notimulti-config` Secret is **bootstrap-only**: an init
container copies it onto the volume the first time the volume is empty and never
overwrites an existing file. Editing the Secret after first boot has no effect on
the running server. Rotate keys and change provider settings by writing files on
the volume — the Settings UI/API is the supported path for providers, and
`api-keys.json` is edited on the volume directly.

## Where configuration lives

- `CONFIG_DIR=/app/configs` is the PVC `notimulti-config` (100Mi, `ReadWriteOnce`,
  storage class `main-ssd`), mounted read-write in the `notimulti` container.
- The volume holds:
  - `api-keys.json` — API keys, the `enabled` flag and the optional `admin` flag.
  - `rate-limits.json` — optional key quotas and provider send rates; the
    built-in defaults apply when it is absent.
  - `<provider-id>.json` — one file per provider (Telegram or email), including
    credentials.
- The deployment sets `CONFIG_AUTO_INIT=false`. First-run bootstrap would otherwise create
  a new `api-keys.json` (printing a fresh admin key into the pod log) and
  `rate-limits.json` whenever the volume lacks them. Here a missing seed must surface as
  `503` so a wiped volume or a broken Secret is visible instead of self-healing with a
  credential nobody chose.
- On every pod start the `seed-configs` init container mounts the
  `notimulti-config` Secret at `/seed` and runs
  `cp -n /seed/* /app/configs/ 2>/dev/null; true`. `cp -n` is no-clobber, so:
  - first boot on an empty PVC — every file in the Secret is copied in;
  - every later boot — existing files are left exactly as they are.
- The running server watches the directory. A file written by the UI/API or copied
  in by hand is picked up without a restart (provider reload is debounced by about
  300 ms; `api-keys.json` is reloaded in place). An invalid file is rejected, the
  previous known-good configuration stays active, and an error is logged.
- The volume survives pod restarts and pod deletion. It does **not** survive PVC
  deletion. It is not stored in git and is not backed up automatically.

## Inspecting the volume

```bash
export KUBECONFIG=/home/hermesagent/.hermes/secrets/okd-playground.kubeconfig
NS=hermes-playground
POD=$(oc get pod -n "$NS" -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

# File names, sizes and modes — does not print credentials.
oc exec -n "$NS" "$POD" -- ls -l /app/configs

# Which configuration was seeded/loaded (key ids are logged, key values are not).
oc logs -n "$NS" "$POD" | grep -E "API keys loaded|Configuration watcher initialized"
```

Printing a file prints its secrets. Prefer pulling a copy to a protected local
directory before reading or editing it:

```bash
mkdir -p ./notimulti-config-backup && chmod 700 ./notimulti-config-backup
oc cp "$NS/$POD":/app/configs/api-keys.json ./notimulti-config-backup/api-keys.json
chmod 600 ./notimulti-config-backup/api-keys.json
```

## Validating configuration before a restart

`--check-config` prints the same aggregated report the next pod start would
print, then exits without serving. It writes nothing, opens no database and
binds no port. Run the binary directly — the entrypoint creates directories and
fixes ownership, which check mode deliberately never does:

```bash
oc exec -n "$NS" "$POD" -- /app/server --check-config

# Exit codes: 0 clean, 1 fatal (the pod would refuse to start), 2 degraded.
# Add --json for the machine-readable report used by deploy gates.
```

## Backing up

The volume contains API keys, bot tokens and SMTP passwords. Treat the backup with
the same care as the Secret: keep it outside the repository, mode `700`/`600`, and
encrypt it at rest if it leaves this machine.

```bash
POD=$(oc get pod -n "$NS" -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

mkdir -p ./notimulti-config-backup && chmod 700 ./notimulti-config-backup
oc rsync -n "$NS" --strategy=tar \
  "$POD":/app/configs/ ./notimulti-config-backup/

ls -l ./notimulti-config-backup
for f in ./notimulti-config-backup/*.json; do
  jq -e . "$f" >/dev/null && echo "valid JSON: $f"
done
```

Back up the bootstrap Secret too if you rely on it for disaster recovery
(`oc get secret notimulti-config -n "$NS" -o yaml`); it is not the live
configuration, but it is what a fresh volume is seeded from.

## Restoring

### One file (most common)

After a bad edit or an accidental delete, push the backed-up file back. The watcher
reloads it; no restart is needed.

```bash
POD=$(oc get pod -n "$NS" -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

oc cp ./notimulti-config-backup/telegram-alerts.json \
  "$NS/$POD":/app/configs/telegram-alerts.json

oc logs -n "$NS" "$POD" | tail -20
```

If the restored file is invalid, the server keeps the previous provider and logs
the validation error. Fix the file and copy it again.

### The whole volume

```bash
POD=$(oc get pod -n "$NS" -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

oc rsync -n "$NS" --strategy=tar \
  ./notimulti-config-backup/ "$POD":/app/configs/
```

`oc rsync` without `--delete` leaves files that exist on the volume but not in the
backup. Those stale provider files will still be loaded — delete them explicitly
if the backup represents the complete intended configuration.

### After the PVC itself was lost

1. Make sure the `notimulti-config` Secret exists (the init container mounts it;
   its contents can be placeholders if you are restoring from a backup).
2. Recreate the claim with `oc apply -f .` from the overlay directory — this
   creates an empty PVC and scales the Deployment back to 1.
3. Wait for the pod, then restore the backup into `/app/configs` with the
   whole-volume command above. The seed init container will have copied the
   Secret's files first; the restore overwrites the matching files, but any
   Secret-only file not present in the backup remains on the volume. Remove
   anything you did not intend to restore.

## Forcing a re-seed from the Secret

Only do this when you deliberately want the Secret's content to replace the
volume. **It destroys every volume-only change** (UI edits, rotated keys) that is
not in the Secret or in a backup. Back up first.

```bash
POD=$(oc get pod -n "$NS" -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

# 0. Back up the volume (see above). Then stop the pod; the volume is RWO and
#    the Deployment strategy is Recreate, so scale down before replacing the PVC.
oc scale deploy/notimulti -n "$NS" --replicas=0
oc wait --for=delete "pod/$POD" -n "$NS" --timeout=120s

# 1. Optionally update the Secret — whatever it contains now becomes the seed.
oc create secret generic notimulti-config -n "$NS" \
  --from-file=api-keys.json --from-file=telegram-alerts.json \
  --dry-run=client -o yaml | oc apply -f -

# 2. Delete the claim; step 3 recreates it empty so the init container seeds it.
oc delete pvc notimulti-config -n "$NS"

# 3. Re-apply the overlay: creates the PVC and scales the Deployment to 1.
oc apply -f .
oc rollout status deploy/notimulti -n "$NS" --timeout=180s
oc exec -n "$NS" deploy/notimulti -- ls -l /app/configs
```

`cp -n` copies only what the Secret contains. If `api-keys.json` is missing from
the Secret, the server starts with zero keys and every gated request returns `503`
until a key file is put on the volume by hand (`oc cp`, see
[Key rotation](#key-rotation)).

## Key rotation

`api-keys.json` lives on the volume and is hot-reloaded. `oc edit secret` no longer
rotates a running server's keys; the Secret matters only for a fresh volume.

```bash
POD=$(oc get pod -n "$NS" -l app=notimulti -o jsonpath='{.items[0].metadata.name}')

# 1. Pull the current key file.
oc cp "$NS/$POD":/app/configs/api-keys.json ./api-keys.json
chmod 600 ./api-keys.json

# 2. Generate a new entry if needed. -admin grants provider-write authority;
#    omit it for a send-only key.
(cd backend && go run ./cmd/keygen -id ops-admin -admin)

# 3. Edit ./api-keys.json: add the new entry, then disable ("enabled": false)
#    or remove the old one. Keep the file valid JSON.

# 4. Push it back. The watcher reloads the file in place — no restart.
oc cp ./api-keys.json "$NS/$POD":/app/configs/api-keys.json

# 5. Confirm the reload and test the new key.
oc logs -n "$NS" "$POD" | grep "API keys loaded"
curl -sk -H "X-API-Key: <new-key>" "https://<route-host>/api/v1/providers"
```

Notes:

- A malformed `api-keys.json` is rejected and the last known-good set stays
  active, so a typo does not lock you out. Fix the file and copy it again.
- Zero enabled keys fails closed: gated requests return `503` until at least one
  valid key exists.
- Disabling or removing an entry revokes it on the next reload. Existing client
  credentials are not cached elsewhere by the server.

## Read-only deployments

The generic `deploy/k8s/` StatefulSet mounts a ConfigMap read-only and
`api-keys.json` from a Secret `subPath`; it does not use a config PVC. In that
layout the write API returns `503 {"error":"config directory is read-only"}`, and
configuration changes belong in the ConfigMap/Secret plus a rollout. Everything
above applies only to the PVC-based overlay.

## Rules of thumb

- The Secret seeds an empty PVC once; after that the PVC is the source of truth.
- Back up before deleting the PVC, replacing the Secret flow, or bulk-editing.
- Backups contain credentials — never commit them.
- Scale to 0 before deleting/replacing the `ReadWriteOnce` config PVC.
