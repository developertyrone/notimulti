# Kubernetes Deployment Guide

This directory contains Kubernetes manifests for deploying the notimulti notification server.

## Prerequisites

- Kubernetes cluster (1.19+)
- kubectl configured to access your cluster
- Container image built and pushed to a registry (or available locally)

## Quick Start

### 1. Build and Load Docker Image

```bash
# Build the Docker image
docker build -t notimulti:latest -f ../Dockerfile ..

# For local clusters (minikube, kind, k3s), load the image:
# Minikube:
minikube image load notimulti:latest

# Kind:
kind load docker-image notimulti:latest

# For production, push to your registry:
# docker tag notimulti:latest your-registry.com/notimulti:latest
# docker push your-registry.com/notimulti:latest
```

### 2. Configure Provider Settings

Edit `configmap.yaml` with your actual provider credentials:

```bash
# Edit the ConfigMap
kubectl edit configmap notimulti-config

# Or apply from edited file
kubectl apply -f configmap.yaml
```

**Important**: Update these values in `configmap.yaml`:
- Telegram: `bot_token`, `default_chat_id`
- Email: `smtp_host`, `smtp_port`, `smtp_username`, `smtp_password`, `from_address`

### 3. Create the API Key Secret

All API endpoints except `/api/v1/health`, `/api/v1/ready`, `/api/v1/docs`, and
`/api/v1/openapi.yaml` require an `X-API-Key` header. The StatefulSet mounts
`api-keys.json` from the `notimulti-api-keys` Secret.

The example Secret in `api-keys-secret.yaml` contains an empty key. Empty keys
are ignored, so the server fails closed (gated requests return `503`) until you
add a real one:

```bash
# From deploy/k8s/ — generate one ready-to-paste entry
(cd ../../backend && go run ./cmd/keygen -id k8s)

# Paste the entry into api-keys.json in the Secret, then apply it
$EDITOR api-keys-secret.yaml
kubectl apply -f api-keys-secret.yaml
```

Alternatively, create the Secret from a local key file:

```bash
kubectl create secret generic notimulti-api-keys \
  --from-file=api-keys.json=./api-keys.json \
  --dry-run=client -o yaml | kubectl apply -f -
```

Never commit a real key to `api-keys-secret.yaml`; keep the working file
outside version control.

### 4. Deploy to Kubernetes

```bash
# Create namespace (optional)
kubectl create namespace notimulti

# Apply all manifests (the Secret must exist before the StatefulSet starts)
kubectl apply -f api-keys-secret.yaml
kubectl apply -f configmap.yaml
kubectl apply -f pvc.yaml
kubectl apply -f deployment.yaml
kubectl apply -f service.yaml

# Optional: Apply ingress for external access
kubectl apply -f ingress.yaml
```

### 5. Verify Deployment

```bash
# Check pod status
kubectl get pods -l app=notimulti

# Check logs
kubectl logs -l app=notimulti -f

# Check service
kubectl get svc notimulti

# Port forward to access locally
kubectl port-forward svc/notimulti 8080:80
```

Access the application at http://localhost:8080 — the UI prompts for the API
key on first load.

## Manifest Files

### deployment.yaml
- **Type**: StatefulSet
- **Replicas**: 1 (single instance for SQLite)
- **Security**: Runs as non-root user (UID 1000)
- **Probes**: 
  - Liveness: `/api/v1/health` (checks if container is alive)
  - Readiness: `/api/v1/ready` (checks database + providers)
- **Resources**:
  - Requests: 128Mi memory, 100m CPU
  - Limits: 512Mi memory, 500m CPU

### service.yaml
- **Type**: ClusterIP
- **Port**: 80 → 8080 (container)
- **Selector**: app=notimulti

### configmap.yaml
- **Purpose**: Provider configuration files
- **Files**: 
  - `telegram-alerts.json` - Telegram provider config
  - `email-prod.json` - Email provider config
- **⚠️ Update with real credentials before deployment**

### api-keys-secret.yaml
- **Purpose**: API key file for `X-API-Key` authentication
- **Contents**: `api-keys.json` with `{"id", "key", "enabled"}` entries
- **⚠️ The shipped key is empty (ignored); add a real `keygen` entry before
  deployment, and never commit the real key**
- **Mount**: `/app/configs/api-keys.json` via `subPath` (read-only)

### pvc.yaml
- **Type**: PersistentVolumeClaim
- **Access**: ReadWriteOnce
- **Size**: 10Gi
- **Purpose**: Database persistence

### ingress.yaml (optional)
- **Type**: Ingress
- **Purpose**: External HTTPS access
- **Requires**: Ingress controller (nginx, traefik, etc.)
- **⚠️ Update `host` with your domain**

## Configuration

### Environment Variables

Set via deployment.yaml or override with ConfigMap:

```yaml
env:
- name: PORT
  value: "8080"
- name: LOG_LEVEL
  value: "info"  # debug, info, warn, error
- name: CONFIG_DIR
  value: "/app/configs"
- name: DB_PATH
  value: "/app/data/notifications.db"
- name: LOG_RETENTION_DAYS
  value: "90"
```

Never set `AUTH_DISABLED` in Kubernetes: it disables API-key checks for every
request. Leave it unset so the server enforces the keys in the Secret.

### Volume Mounts

- **Config**: `/app/configs` (ConfigMap, read-only)
- **API keys**: `/app/configs/api-keys.json` (Secret, read-only, `subPath`)
- **Data**: `/app/data` (PVC, read-write for database)

The Secret is mounted with `subPath` so it can sit inside the ConfigMap
directory. `subPath` mounts do not receive Secret updates — see
[Rotate API Keys](#rotate-api-keys).

## Scaling Considerations

**⚠️ Important**: This application uses SQLite and should run with `replicas: 1`.

For high availability or horizontal scaling:
1. Replace SQLite with PostgreSQL/MySQL
2. Update deployment to use Deployment instead of StatefulSet
3. Increase replicas as needed
4. Configure external database connection

## Monitoring

### Health Checks

```bash
# Liveness probe endpoint
curl http://pod-ip:8080/api/v1/health

# Readiness probe endpoint (checks database + providers)
curl http://pod-ip:8080/api/v1/ready
```

### Metrics

```bash
# View pod metrics
kubectl top pod -l app=notimulti

# View logs
kubectl logs -l app=notimulti --tail=100 -f
```

## Troubleshooting

### Pod not starting

```bash
# Check pod events
kubectl describe pod -l app=notimulti

# Check logs
kubectl logs -l app=notimulti

# Common issues:
# - Image pull errors: Verify image name/registry
# - ConfigMap missing: Apply configmap.yaml first
# - PVC pending: Check storage class availability
```

### Database persistence issues

```bash
# Check PVC status
kubectl get pvc

# Check volume mount
kubectl exec -it notimulti-0 -- ls -la /app/data

# Verify permissions (should be owned by UID 1000)
kubectl exec -it notimulti-0 -- ls -ln /app/data
```

### Configuration not loading

```bash
# Verify ConfigMap exists
kubectl get configmap notimulti-config

# Check mounted config files
kubectl exec -it notimulti-0 -- ls -la /app/configs

# View actual config content
kubectl exec -it notimulti-0 -- cat /app/configs/telegram-alerts.json

# Verify the API key Secret exists and is mounted (do not print its contents)
kubectl get secret notimulti-api-keys
kubectl exec -it notimulti-0 -- ls -l /app/configs/api-keys.json

# The server logs the enabled-key count at startup and on reload
kubectl logs notimulti-0 | grep "API keys loaded"
```

## Updating

### Update Configuration

```bash
# Edit ConfigMap
kubectl edit configmap notimulti-config

# Restart pod to reload config (if no file watcher)
kubectl rollout restart statefulset/notimulti
```

### Rotate API Keys

Edit the entries in the Secret's `api-keys.json` just as you would the local
file: add an entry to grant access, set `"enabled": false` to suspend a key, or
delete an entry to revoke it.

```bash
# 1. Update the Secret (edit the manifest, or use --from-file)
kubectl apply -f api-keys-secret.yaml

# 2. Restart so the subPath mount picks up the new Secret contents
kubectl rollout restart statefulset/notimulti
kubectl rollout status statefulset/notimulti

# 3. Confirm the reload and enabled-key count
kubectl logs notimulti-0 | grep "API keys loaded"
```

**`subPath` caveat:** Kubernetes updates a Secret volume in place, but a
`subPath` mount is a bind mount of one file and is not refreshed when the
Secret changes. Unlike the local filesystem case (where the watcher reloads
`api-keys.json` immediately), a Kubernetes rotation therefore requires the
pod restart above. Avoid `AUTH_DISABLED` as a workaround.

A malformed `api-keys.json` keeps the last known-good keys and logs `ERROR`; if
the Secret is emptied or has no enabled entries, gated requests return `503`
while `/health` and `/ready` stay available.

### Update Application

```bash
# Build and push new image with version tag
docker build -t notimulti:v1.1.0 -f ../Dockerfile ..
docker push your-registry.com/notimulti:v1.1.0

# Update deployment image
kubectl set image statefulset/notimulti notimulti=notimulti:v1.1.0

# Or edit deployment.yaml and apply
kubectl apply -f deployment.yaml
```

## Cleanup

```bash
# Delete all resources
kubectl delete -f ingress.yaml
kubectl delete -f service.yaml
kubectl delete -f deployment.yaml
kubectl delete -f pvc.yaml
kubectl delete -f configmap.yaml
kubectl delete -f api-keys-secret.yaml

# Or delete by label
kubectl delete all,pvc,configmap,secret -l app=notimulti
```

## Production Best Practices

1. **Use Secrets for sensitive data** (not ConfigMaps)
   ```bash
   kubectl create secret generic notimulti-secrets \
     --from-literal=telegram-token=YOUR_TOKEN \
     --from-literal=smtp-password=YOUR_PASSWORD

   # API keys: keep api-keys.json out of version control
   kubectl create secret generic notimulti-api-keys \
     --from-file=api-keys.json=./api-keys.json
   ```

2. **Enable TLS/HTTPS** via Ingress with cert-manager

3. **Set resource limits** appropriate for your workload

4. **Use namespace isolation**
   ```bash
   kubectl create namespace notimulti
   kubectl apply -f . -n notimulti
   ```

5. **Implement monitoring** with Prometheus/Grafana

6. **Configure backup** for PVC data

7. **Use image tags** (not `latest`) for version control

## Support

For issues or questions:
- Check application logs: `kubectl logs -l app=notimulti`
- Review pod events: `kubectl describe pod -l app=notimulti`
- Verify provider configurations in ConfigMap
- Test health endpoints directly
