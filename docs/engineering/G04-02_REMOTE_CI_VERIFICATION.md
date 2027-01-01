# G04-02 Remote CI Verification

**Status — Remote CI succeeded. Gate 04 is eligible for independent acceptance.**

## Release identity

| Field | Value |
| --- | --- |
| Repository | [noppharat2784/nexus-inventory](https://github.com/noppharat2784/nexus-inventory) |
| Branch | `integration/frontend-backend` |
| Reviewed baseline | `8a70d01ab1c1f779134b5003c1d370ef6c9701f9` |
| Published and verified commit | `86d4a2d6a7e8e3118e54b74194da6cd93bcebb6a` |
| Release commit subject | `feat: enforce atomic inventory operations and add engineering verification pipeline` |
| Workflow and trigger | `CI`, `push` |
| Workflow run ID and URL | [53123528079](https://github.com/noppharat2784/nexus-inventory/actions/runs/53123528079) |
| Runner | GitHub-hosted Ubuntu 24.04.5, image `ubuntu-24.04` version `20261129.29.1`, Go 1.26.5 linux/amd64 |
| Final conclusion | `completed / success` |

## Release preflight

The release index contained 56 intended files. The staged content matched the accepted review archives after accounting for the addition of `TestPostgresProductInputCompatibility` and trailing-whitespace cleanup in one evidence log. The baseline audit was reviewed separately and received trailing-whitespace cleanup. The staged diff and raw blobs were checked for credentials, password-bearing URLs, key material, dump signatures, and excluded paths. Password matches were limited to generated variables, a development placeholder, and redacted values. The staged and unstaged whitespace checks passed.

The existing `frontend/package-lock.json` edit was identified in the G00 baseline as a pre-existing local change. It remains outside the release commit. Local environment files, dependency and build directories, temporary files, and review archives were excluded. Environment templates and versioned SQL were preserved.

| Local check | Result |
| --- | --- |
| `actionlint` 1.7.12 and `go vet ./cmd/... ./internal/...` | Exit 0. |
| `go test -race -count=1 ./cmd/... ./internal/...` | Exit 0. |
| Fresh PostgreSQL 18.7 service and workflow ownership bootstrap | TCP healthcheck passed and the workflow Bash block exited 0. |
| Full tagged race suite and event guard | Exit 0. The guard reported all 17 named passes and no skipped tests. Removing the new compatibility pass from the result feed caused the guard to exit 1. |
| Production API Docker image build | Exit 0. The owned PostgreSQL test container stopped and was removed. |
| Frontend test, lint and build | Exit 0. Five tests passed. The build reported the existing bundle-size warning. |

## Remote evidence

GitHub returned this run when queried for the exact release SHA and the `push` event. The checkout log independently confirmed the full SHA on `integration/frontend-backend`.

| Job or step | Conclusion |
| --- | --- |
| [`verify` job 164503950634](https://github.com/noppharat2784/nexus-inventory/actions/runs/53123528079/job/164503950634) | Success |
| Runner setup and PostgreSQL service initialization | Success. The TCP healthcheck reported healthy. |
| Checkout and Go setup | Success. Both ran on the verified job. |
| Go vet and race-enabled unit tests | Success. Both steps completed. |
| Isolated database ownership bootstrap | Success |
| Full tagged PostgreSQL suite with race detection | Success. All 17 names from the committed guard were independently matched against individual JSON pass events. Zero test-level skip events were found. This includes `TestPostgresProductInputCompatibility`. |
| Build API image | Success. Docker built and tagged `nexus-api:ci`. |
| Post-action cleanup, service stop, and job completion | Success |

Sanitized excerpts from the remote job log:

```text
postgres service is healthy.
go version go1.26.5 linux/amd64
Verified 17 required PostgreSQL test passes and no skipped tests.
#15 writing image sha256:8a0d416777103284cad71f0e84cc5e81d36af92f78882274c0a0d21eca791c01 done
#15 naming to docker.io/library/nexus-api:ci done
```

The remote capacity test recorded 10 successful reservations, 40 insufficient-stock rejections, and zero unexpected errors. No remote job or step failures were observed. The build produced an image on the CI runner. Deployment was outside the verification scope.

## Working tree

`integration/frontend-backend` is aligned with its tracked remote branch. The index is empty. `frontend/package-lock.json` remains modified from the preflight baseline, and this evidence report is untracked. No follow-up commit was created.
