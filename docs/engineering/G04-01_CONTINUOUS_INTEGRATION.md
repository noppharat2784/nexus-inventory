# G04-01 Continuous Integration

**CI IMPLEMENTED — REMOTE EXECUTION PENDING**

## Baseline and files

Branch `integration/frontend-backend` started at `8a70d01ab1c1f779134b5003c1d370ef6c9701f9` with the accepted G01–G03 changes and review evidence in the working tree. The review ZIP records the initial status. The scoped source inventory contains every first-party Go package under `./cmd/...` and `./internal/...`, including the integration-only test helper. Go files under frontend dependencies are outside that scope.

- `.github/workflows/ci.yml` adds the hosted workflow.
- `.gitignore` excludes local environment files, common credential and dump files, dependency and build directories, and source-review ZIPs. Checked-in `.env.example` templates and versioned SQL source remain eligible for release.
- This report and `docs/engineering/g04-01-evidence/` record the implementation and local verification. The production source, Dockerfile, schema, and test database helper retain their accepted behavior.

## Workflow and test database

The workflow runs on pushes, pull requests and manual dispatch on GitHub-hosted Ubuntu 24.04. Repository access is read-only and checkout does not retain the token. Checkout is versioned at `v7.0.1`. Setup Go is versioned at `v7.1.0` and reads the version from `go.mod` (1.26.5). [Checkout release](https://github.com/actions/checkout/releases/tag/v7.0.1), [Setup Go release](https://github.com/actions/setup-go/releases/tag/v7.1.0).

GitHub Actions starts a job-owned `postgres:18.7-bookworm` service and assigns an available host port for TCP 5432. Its healthcheck targets the TCP listener, so it waits for the normal server after initialization. The GitHub service publishes an allocated port and the test client connects through `127.0.0.1`. [GitHub PostgreSQL service containers](https://docs.github.com/en/actions/tutorials/use-containerized-services/create-postgresql-service-containers).

PostgreSQL obtains an ephemeral bootstrap password from the container kernel's UUID source. The bootstrap step generates a separate random test password and a 32-character ownership token. It uses the service container ID supplied by Actions to set the test role password over the container's local Unix socket and write the expected `nexus-g02:<token>` database comment. It masks the password, token, and URL before adding `TEST_DATABASE_URL` and `TEST_DATABASE_OWNER` to the job environment.

The existing test helper independently checks `nexus_g02_test` as database and role, the owner, the marker, and the search path. It creates one test-owned schema per fixture using `sql/001_schema.sql`. The existing seed test uses `sql/002_seed.sql` in its own schema.

## Required checks

```sh
go vet ./cmd/... ./internal/...
go test -race -count=1 -v ./cmd/... ./internal/...
go test -tags=integration -race -count=1 -v -json ./cmd/... ./internal/...
docker build --tag nexus-api:ci .
```

The JSON event check requires named test passes from the first-party web package, including the independent inventory and ledger fixture, seed, reservation lifecycle, real error mapping, all four rollback cases, the 50-worker capacity case, both terminal transition races, all four cross-operation cases, and the health endpoint test. A package-only pass, missing required test, or skipped test fails the integration step. Bash pipefail also preserves the Go command's failure through `tee`.

## Local verification

| Check | Actual result |
| --- | --- |
| `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12 .github/workflows/ci.yml` | Exit 0 for the final configuration. The first lint run caught the numeric service-port index. The workflow now uses the string key `'5432'`. |
| Docker service startup and ownership bootstrap | Docker Engine 29.10.2 started a fresh `postgres:18.7-bookworm` container on a dynamically chosen loopback port. The configured TCP health probe reached healthy. The Bash bootstrap block exited 0 using the container ID and mapped port. |
| First-party Go vet and race unit tests | Both exited 0 on Go 1.26.5 Windows amd64. |
| Full tagged PostgreSQL suite and event guard | The real race-enabled tagged command exited 0. The workflow's verifier confirmed all 16 named passes and zero skipped tests. A package-only PASS feed was rejected with exit 1. |
| Production Dockerfile build | Exit 0 with the local rehearsal tag `nexus-api:g04-67189342fca8`. |
| Release exclusions | `git ls-files -ci --exclude-standard` returned no tracked ignored paths. `git check-ignore` confirmed the local frontend environment file, representative secret/dump paths, dependencies, build output, and source-review ZIPs are ignored. The `.env.example` templates remain eligible. |

The rehearsal used the workstation's Windows Go runner and Linux Docker engine. It stopped the job-owned test container, and Docker removed the container and its anonymous volume. The uniquely tagged rehearsal image remains. No GitHub workflow was dispatched. [Local verification](g04-01-evidence/local-checks.log), [workflow lint](g04-01-evidence/actionlint.log), [unit results](g04-01-evidence/unit-race.log), [PostgreSQL test events](g04-01-evidence/postgres-events.log), [Docker build](g04-01-evidence/docker-build.log).

## Remote acceptance

The first authorized GitHub run must confirm service startup and health, ownership bootstrap and masking, the vet and race steps, individual required PostgreSQL test passes with zero skips, and a successful build of the accepted Dockerfile. The workflow's trigger behavior, hosted runner environment, and Actions service wiring remain pending remote execution. Normal CI runs one full tagged suite. Gate 02 already holds the separate 20-repeat contention evidence.
