# G05-01 Minimum Portfolio Release Readiness

## Release reference

| Item | Verified reference |
| --- | --- |
| Repository | [noppharat2784/nexus-inventory](https://github.com/noppharat2784/nexus-inventory) |
| Verified branch and commit | `integration/frontend-backend` at `86d4a2d6a7e8e3118e54b74194da6cd93bcebb6a` |
| Accepted remote run | [CI push run 53123528079](https://github.com/noppharat2784/nexus-inventory/actions/runs/53123528079) |
| Default branch at review | `main` at `afcce96838b12e4c5fd8a3718400cc1e7ba2cb03` |

The README at the verified integration commit was empty. Remote `main` currently has an earlier portfolio README and has diverged from the verified integration commit. GitHub returned no push CI run for the inspected default-branch tip. The new README links to the exact accepted feature-branch run. Default-branch publication requires separate owner review of the divergence.

## Documentation package

- The [README](../../README.md) describes the system, how to run it, and what was verified.
- The [architecture diagrams](../architecture.md) show the host and Compose boundaries and the reservation commit transaction.
- The [locking ADR](../adr/0001-postgresql-inventory-locking.md) records the decision, alternatives, rollback behavior, and correctness boundary.
- The accepted [G04-02 remote verification report](G04-02_REMOTE_CI_VERIFICATION.md) remains the record of the actual workflow, steps, test events and log excerpts.

## Engineering verification summary

**Gate 02, local PostgreSQL contention.** Against physical stock of 10, 50 concurrent workers attempted to reserve one unit each. Each targeted run recorded **10 successes, 40 insufficient-stock rejections, and zero unexpected errors**. The test checked exactly 10 reserved units and reservation rows, zero available stock, unchanged actual stock, and zero stock movements. The separate 20-repeat contention run recorded 200 successes and 800 expected rejections across the capacity scenarios. Normal CI runs one full tagged suite.

The suite exercised competing commit requests, commit versus release, reservation creation versus Stock OUT, reservation resize versus creation, Product deletion versus reservation creation, and stock movements alongside metadata writes. Independent SQL reads checked committed inventory balances, reservation rows, movement rows and referential integrity. The ledger check compares movement deltas against a captured opening balance. The rollback suite exercised reservation-commit OUT insertion failure, stock-movement insertion failure, pre-commit response-row read failure, and cancellation while the Product lock was held. [Gate 02 results](G02_ENGINEERING_VERIFICATION.md).

**Gate 04, remote CI.** The accepted GitHub-hosted Ubuntu run passed Go vet, race-enabled unit and PostgreSQL integration tests, all 17 named PostgreSQL test events with zero skipped tests, and the API Docker build. The run used PostgreSQL 18.7 and the guarded test database bootstrap. [Gate 04 results](G04-02_REMOTE_CI_VERIFICATION.md).

Go's race detector checks in-process memory access. The PostgreSQL tests check database outcomes for specified concurrent operations and failure cases. Their scope is engineering verification of those cases. Performance benchmarking remains future work.

## Release boundary

The release candidate is a local engineering portfolio project. It has no production authentication or authorization, idempotency guarantee, recovery for ambiguous commits, or legacy reservation migration. The container setup is for local development. Frontend containerization and verified production cloud deployment are outside the current release. Redis, reservation TTL, and performance benchmarking remain future work.

## Documentation validation

| Check | Result |
| --- | --- |
| Base Compose setup | `config --quiet` and `up -d --build --wait` succeeded on Docker Engine 29.10.2. `GET /healthz` and `GET /api/products` returned 200. The fresh base database returned zero products. |
| Explicit demo setup | The base file plus the demo overlay started in a separate fresh project. Both HTTP checks returned 200 and the API returned three seeded products. |
| Compose isolation | Each smoke run used generated credentials and an available loopback port, with no workspace environment file written. Each test project's containers, network and owned volume were removed. |
| Frontend setup | In an isolated copy of the committed frontend, `npm ci`, `npm test`, `npm run lint`, and `npm run build` exited 0. Five tests passed. The build emitted a chunk-size warning. |
| Mermaid | Mermaid 11.12.2 parsed both flowcharts and the reservation sequence without errors. |
| Links and working tree | 31 relative links resolved across the four release documents. `git diff --check` passed. The pre-existing local lockfile edit and the G04-02 report were preserved. |

The G05-01 baseline install reported 11 affected dependency records. The subsequent reviewed dependency candidate cleared all high and critical findings. Its production-filtered audit returned zero findings. Three moderate records remain in the ESLint development path and were accepted by the Engineering Owner for the local portfolio release. [Remediation evidence](G05-02R_DEPENDENCY_REMEDIATION.md).

## Review status

The Engineering Owner accepted the portfolio documentation. [Controlled publication evidence](G05-02_RELEASE_PUBLICATION.md) records the release worktree, candidate verification, and PR status.
