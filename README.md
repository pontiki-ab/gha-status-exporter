# gha-status-exporter

A Prometheus exporter for GitHub Actions. It reports whether the latest run of each workflow failed on the default
branch. One process watches every repo of one GitHub user or org, so a Grafana alert can push a message when `main`
breaks. The Helm chart runs one process per owner.

## Why

Existing exporters list org repos only, or report in-progress runs as failures. This one works for a user account and
counts only completed runs.

- A workflow counts as failed while its newest decisive run failed. The next passing run resolves it.
- A decisive run is the newest completed run on the default branch with the conclusion `success`, `failure`,
  `timed_out` or `startup_failure`.
- Runs that end `cancelled`, `neutral`, `skipped`, `stale` or `action_required` are skipped, and the run before
  decides. Many repos set `cancel-in-progress`, so cancelled runs on `main` are routine.
- Queued and in-progress runs never come back from the query, so they never count.
- Forks, archived repos and disabled repos are left out.
- Workflows whose path starts with `dynamic/` are left out. GitHub runs them, not the repo.
- Runs from a fork PR whose branch is named like the default branch are ignored.

## Metrics

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `gha_workflow_last_run_failed` | gauge | `owner`, `repo`, `branch`, `workflow`, `workflow_name` | 1 if the latest decisive run failed, else 0 |
| `gha_workflow_last_run_timestamp_seconds` | gauge | same | `updated_at` of that run |
| `gha_exporter_build_info` | gauge | `owner`, `version` | always 1 |
| `gha_exporter_scan_success` | gauge | `owner` | 1 if the last scan read every repo, else 0. Starts at 0 |
| `gha_exporter_job_runs_total` | counter | `owner`, `task="scan"`, `result` | scans by result, `success` or `error` |
| `gha_exporter_job_duration_seconds` | histogram | `owner`, `task="scan"` | length of each scan |
| `gha_exporter_job_last_success_timestamp_seconds` | gauge | `owner`, `task="scan"` | end of the last scan that read every repo. 0 until the first one |
| `gha_exporter_repos` | gauge | `owner` | repos in the last scan, after filtering |
| `gha_exporter_rate_limit_remaining` | gauge | `owner` | last `x-ratelimit-remaining` |

- `owner` is the value of `GHA_STATUS_OWNER`. Every series of a process carries the same `owner`, so one alert rule
  can cover several exporters with `by (owner)`.
- `workflow` is the file name, such as `build-push.yaml`. `workflow_name` is the display name.
- A workflow with no decisive run in its last 20 completed runs has no series.
- A repo that fails to read keeps its previous series and sets `gha_exporter_scan_success` to 0.
  A repo that leaves the list loses its series.
- The `job_*` series come from `gokit/jobmetrics`. `/metrics` also has the Go, process and `go_build_info` series.
- The log line `scan failed` holds the reason of a failed scan.

## Configuration

Each setting is an env var or a flag. A flag wins over its env var. An empty env var counts as unset.

| Env | Flag | Default | Meaning |
|---|---|---|---|
| `GHA_STATUS_OWNER` | `--owner` | required | user or org whose repos are watched |
| `GHA_STATUS_TOKEN` | `--token` | required | fine-grained personal access token |
| `GHA_STATUS_SCAN_INTERVAL` | `--scan-interval` | `5m` | time between scan starts |
| `GHA_STATUS_RATE_LIMIT_RESERVE` | `--rate-limit-reserve` | `1000` | skip a scan while fewer API requests than this remain |
| `GHA_STATUS_MAX_RUN_AGE` | `--max-run-age` | `0` | drop a workflow whose deciding run was created longer ago than this. The age counts from creation, so re-running an old run does not bring it back. A Go duration such as `192h`, or whole days such as `8d`. `0` is off |
| `GHA_STATUS_LISTEN` | `--listen` | `:8080` | probes and `/metrics` |
| `GHA_STATUS_LOG_LEVEL` | `--log-level` | `info` | zap level |

A workflow that has not run for a long time, for example in a repo whose Actions are disabled, stops alerting once
its deciding run is older than the max age. The exporter then drops both series and does not fall back to an older run.

The process exits at start when the owner or the token is empty, or when a value does not parse.

## Rate limit

- GitHub allows 5000 requests per hour for each user, shared by every token of that user.
- A full scan of about 40 repos costs about 175 requests. The exporter sends `If-None-Match` with the cached ETag
  of each URL. A `304` reply costs nothing.
- The exporter makes at most 4 requests at a time. At 0 requests left it waits for `x-ratelimit-reset`.

## Install

```bash
helm install gha-status-exporter oci://ghcr.io/pontiki-ab/charts/gha-status-exporter \
  --namespace gha-status --create-namespace \
  --set 'owners={yama6a,pontiki-ab}'
```

`owners` lists the GitHub users and orgs to watch. The chart renders one Deployment per owner, named
`<fullname>-<owner in lower case>`, such as `gha-status-exporter-pontiki-ab`. An empty list renders nothing.
`values.yaml` documents every other value.

Each pod reads its token from the Secret `token.secretName`, under a key named exactly like the owner. A pod stays in
`CreateContainerConfigError` until its key exists.

```bash
kubectl -n gha-status create secret generic gha-status-exporter-token \
  --from-literal=yama6a="$YAMA6A_TOKEN" \
  --from-literal=pontiki-ab="$PONTIKI_TOKEN"
```

`maxRunAge` sets `GHA_STATUS_MAX_RUN_AGE`. It defaults to `"0"`, which is off.

### Token

Each owner needs its own fine-grained personal access token with these permissions on all repositories of the owner:

- Actions: read
- Metadata: read

The resource owner of the token must be the watched owner, because a fine-grained token reaches one owner only. A token
for a user lists private repos too. A classic token has no read-only scope for private repos, so do not use one.

### Pod labels

Every pod carries the chart labels `app.kubernetes.io/name` and `app.kubernetes.io/instance`. Select on those two to
reach the pods of all owners, as the PodMonitor does. The label `gha-status-exporter/owner` holds the owner name and
selects the pod of one owner.

### NetworkPolicy

The chart ships none. A policy for the pods needs:

- ingress from the metrics scraper on 8080
- egress to DNS
- egress to `api.github.com` on 443

## Release

- Every PR carries exactly one of the labels `patch`, `minor`, `major` or `skip-release`. CI checks this.
- Renovate labels its PRs `patch`. Relabel by hand when a bump changes a flag, env or behaviour.
- A merge to `main` computes the bump from every PR merged since the last release. The strongest label wins.
- The release builds `linux/amd64` and `linux/arm64`, then pushes the image to `ghcr.io/pontiki-ab/gha-status-exporter`.
- It packages the chart at the same version and pushes it to `oci://ghcr.io/pontiki-ab/charts`.
- It creates the git tag last, so every tag has an image and a chart.

## Development

```bash
make ci      # tidy and generate drift, fmt, lint, vet, race tests, govulncheck, chart
make build
make chart   # helm lint, unit tests, render
make image   # multi-arch, no push
```

The tests run against an `httptest` fake of the GitHub API.

## License

MIT.
