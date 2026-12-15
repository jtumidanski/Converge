# Converge — Kubernetes manifests

These are plain manifests for Converge in hosted multi-user mode on the `bee`
k3s cluster, served at `https://converge.tumidanski`.

> **This directory is live.** Argo CD (Application `converge-main`, defined in
> the k3s repo at `bee/argocd-apps/converge.yml`) syncs it continuously, with
> prune and self-heal on. Every file here except `*.example.yaml` is deployed
> state, not a template.

## Files

| File                  | Purpose                                                                        |
| --------------------- | ------------------------------------------------------------------------------ |
| `namespace.yaml`      | The `converge` namespace. Carries `Prune=false`.                               |
| `pvc.yaml`            | `converge-data` (Longhorn, 10Gi) at `/data`: database, mirrors, workspaces.     |
| `deployment.yaml`     | Single replica, `Recreate`, uid 10001, read-only root, hosted mode.            |
| `service.yaml`        | ClusterIP on 8080.                                                             |
| `ingress.yaml`        | Traefik `websecure` with a cert-manager `internal-ca` certificate (`converge-tls`). |
| `secret.example.yaml` | Shape of `converge-secret`. Excluded from the sync; create the Secret by hand. |

## First deployment

`converge-secret` must exist before the pod can start. In hosted mode Converge
refuses to start without `CONVERGE_SECRET_KEY`.

```bash
kubectl create namespace converge   # or let Argo create it, then add the Secret
kubectl -n converge create secret generic converge-secret \
  --from-literal=CONVERGE_SECRET_KEY="$(openssl rand -base64 32)"
```

Keep a copy of the key outside the cluster. It encrypts the provider tokens
that users save. Losing or changing the key makes those tokens unreadable, and
every user then has to re-enter theirs. No other data is affected.

Then check the deployment:

```bash
kubectl -n converge get pods,svc,pvc,ingress
curl -s --cacert <internal CA> https://converge.tumidanski/healthz
# {"status":"ok",...,"checks":{"database":"ok","git":"ok"}}
```

The first user registers through the UI.

## Image updates

`deployment.yaml`'s image tag is **written by CI. Do not edit it by hand, and
never set it to a floating tag.** On every push to `main`, `.forgejo/workflows/ci.yml` runs
`publish`, which pushes `registry.tumidanski/jtumidanski/converge:<full sha>`.
Then `bump-manifest` runs:

1. `tools/ci/stale-guard.sh` checks the run. The run is stale if the built
   commit is not on `main`, or if any file other than `deployment.yaml` changed
   on `main` since that commit. A stale run skips, and a newer run pins itself.
2. The job rewrites the image line to the full 40-character SHA, the tag that
   `make docker-build` pushes.
3. It closes older open `bot/image-bump-*` PRs and deletes their branches.
4. It pushes `bot/image-bump-<sha7>`, opens a PR, and schedules a squash
   auto-merge for when checks pass.
5. The PR runs `ci / validate (pull_request)`, which `main`'s protection
   requires. Its merge commit touches only `deployment.yaml`, which the push
   trigger's `paths-ignore` skips, so no further build starts.
6. Argo CD syncs the new pin.

All of the job's API calls and its push use `FORGE_PUSH_TOKEN`. A PR opened with
the job token would not trigger `pull_request` workflows, so its required
check would never report.

**A stuck bump PR:** if `validate` fails on a bump PR, fix `main`. The next
push builds, pins itself, and supersedes the stuck PR. A bump PR closed by hand
is not reopened. Re-running that `bump-manifest` job only logs "PR #n is
closed". To deploy that SHA anyway, push any commit to `main`.

## Why one replica and `Recreate`

The SQLite database sits on a `ReadWriteOnce` volume and cannot be opened from
two nodes at once. The review-build limit is per-process. Login lockout
counters are stored in SQLite, so they survive restarts. `Recreate` stops the old pod, which releases the volume, before
the new pod starts. Each image update therefore causes a few seconds of
downtime.

## Known limitation: the per-IP login throttle is effectively global

Traefik on bee uses `externalTrafficPolicy: Cluster`, so Converge sees node
IPs rather than client IPs, even with `CONVERGE_TRUSTED_PROXY=true`. All
users therefore share the per-IP key: 20 failed logins in 15 minutes from
anyone locks everyone out for up to 15 minutes. The per-user threshold of 5
failures is unaffected. The fix is `externalTrafficPolicy: Local` on
Traefik's Service, in the k3s repo. That is a cluster-wide change.

## Backup

The PVC holds all state. Its `/data/converge.db` holds the accounts, login
sessions and encrypted provider tokens. The mirrors under `/data/repositories`
can be rebuilt by cloning again. For a consistent snapshot, scale the
deployment to zero first:

```bash
kubectl -n converge scale deploy/converge --replicas=0
# ... Longhorn snapshot / backup ...
kubectl -n converge scale deploy/converge --replicas=1
```
