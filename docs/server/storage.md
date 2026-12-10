# Module: `internal/server/storage` — The Artifact Vault (SeaweedFS S3)

**Location:** `internal/server/storage/s3.go` · **Backend:** SeaweedFS via the S3 API
(`aws-sdk-go-v2`)

## Why this module exists

The platform's most important distribution rule: **heavy binaries never flow through the
control plane.** A 150 MB installer fan-out to hundreds of endpoints through PostgreSQL
`BYTEA` or Go request memory would evict hot cache, bloat WAL and backups, and saturate
the API. Instead, PostgreSQL keeps only metadata (S3 key, SHA-256, size), and this module
hands endpoints *short-lived presigned URLs* so bytes move directly between SeaweedFS
and the endpoints.

The module is a deliberately thin, sealed wrapper: everything that touches object
storage goes through these five methods, so the "S3 everywhere, no localfs" rule cannot
be accidentally violated elsewhere in the codebase. Standardizing on the S3 API from
day 1 also means dev (`docker-compose` SeaweedFS) and production (SeaweedFS cluster, or
even real cloud S3) execute the same code path.

## What it provides

### Connection & bucket bootstrap
`NewS3(endpoint, accessKey, secretKey, bucket)` builds a path-style client against a
custom base endpoint (path-style + `BaseEndpoint` is what talking to SeaweedFS requires;
the region is a formality), then `ensureBucket` heads/creates the bucket idempotently.
The server's 15×2s startup retry loop lives in `cmd/rmm-server`, not here.

### `UploadArtifact(key, contentType, reader)` → `{key, sha256, size}`
The only ingestion path (catalog upstream streams, custom installer uploads, agent
release binaries). Design detail worth noting: the stream is **spooled to a temp file
while hashing**, then uploaded seeked-to-zero with an explicit `ContentLength`. A
seekable body lets the S3 SDK send an accurate `Content-Length` (SeaweedFS and signature
calculation both prefer it) without holding a 150 MB MSI in RAM. Returning SHA-256 +
size inline means callers store integrity metadata without a second pass.

### `PresignGet(key, ttl)` — the download side of every rollout
Used by the hub when dispatching `app_deploy` and `agent_update` jobs (TTL 45 min —
see `hub.presignTTL`) and by artifact download endpoints. Endpoints stream directly
from SeaweedFS with native HTTP `Range` resume support over flaky links.

### `PresignPut(key, ttl)` — the failure-log escape hatch
When an MSI install fails, the agent uploads the multi-megabyte `msiexec /l*v` verbose
log **directly** to SeaweedFS using a presigned PUT URL that was pre-provisioned in the
job payload (`FailureLogPutURL`). Failure diagnostics therefore never traverse the mTLS
command channel either.

### `GetObjectBytes(key, maxBytes)` — bounded readback for humans
When a technician views a stored failure log in the console, this reads *at most*
`maxBytes` into memory (hub caps stored/displayed logs at 512 KiB). A 40 MB verbose log
can never OOM the API.

## Typical lifecycle of an artifact

```
POST /api/v1/packages (upload or upstream stream)
   └─ UploadArtifact → key "packages/{id}/{version}/{filename}", sha256, size → row in PostgreSQL
POST deploy → hub dispatches job with PresignGet URL + expected SHA256
   └─ agent: verifies SHA-256 *before* executing installer
on failure → agent PUTs verbose log to PresignPut URL → key recorded on the job row
technician views log → GetObjectBytes(key, 512 KiB)
```

## Gotchas & notes

- Static credentials only; no IAM. Fine for self-hosted SeaweedFS; front with real
  credentials if pointed at cloud S3.
- No server-side listing/deletion APIs are exposed — object GC currently follows package
  deletion in `db`, and orphaned old-version artifacts are an accepted trade-off.
- `UploadArtifact` trusts the caller-chosen object key; key formats
  (`packages/...`, `agent-releases/...`, `failure-logs/...`) are conventions enforced
  by callers, not by this module.
