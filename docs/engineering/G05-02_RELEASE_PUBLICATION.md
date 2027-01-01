# G05-02 Controlled Release Publication

**Owner decision** G05-01 documentation and G05-02R remediation were accepted. Three moderate findings inherited from minimatch in the ESLint development path were accepted within the local portfolio release boundary. Final publication still requires Engineering Owner approval.

## Candidate assembly

- Repository: [noppharat2784/nexus-inventory](https://github.com/noppharat2784/nexus-inventory).
- Isolated branch: `release/minimum-portfolio`, based on verified implementation commit `86d4a2d6a7e8e3118e54b74194da6cd93bcebb6a`.
- Merged `main` tip `afcce96838b12e4c5fd8a3718400cc1e7ba2cb03`. Its one unique change was README-only; the integration tip had nine unique commits. The merge applied cleanly and the resulting README was replaced with the accepted release documentation plus the updated dependency status.
- Candidate manifest and lockfile were copied byte-for-byte from the accepted G05-02R source review ZIP. The original checkout's unrelated lockfile edit remains separate.
- The final dependency state has zero production-filtered findings and three moderate development records. The [remediation report](G05-02R_DEPENDENCY_REMEDIATION.md) gives the scope, applicability, verification and remaining risk.
- Candidate identity, PR and exact-SHA CI evidence are recorded after publication checks. The accepted [implementation CI run](https://github.com/noppharat2784/nexus-inventory/actions/runs/53123528079) covers the earlier integration commit.

## Local release checks

From the isolated checkout on Windows, `npm ci`, `npm test`, `npm run lint`, and `npm run build` each exited 0. The fresh full audit exited 1 with the three accepted moderate records only (`minimatch`, `eslint`, and `@eslint/config-array`). The production-filtered audit exited 0 with no findings. Installed Vite 8.3.7 and cross-spawn 7.1.2 match the accepted candidate. The accepted remediation evidence includes the loopback Windows mock and live API browser checks.

Compared with the verified implementation, the release index includes the following paths:

- `README.md`, `docs/architecture.md`, and `docs/adr/0001-postgresql-inventory-locking.md`.
- `docs/engineering/G04-02_REMOTE_CI_VERIFICATION.md`, `docs/engineering/G05-01_PORTFOLIO_RELEASE_READINESS.md`, `docs/engineering/G05-02R_DEPENDENCY_REMEDIATION.md`, and this publication report.
- `frontend/package.json` and `frontend/package-lock.json`, taken from the verified remediation archive.
- `docs/engineering/g05-02r-evidence/` with `before-full.json`, `before-production.json`, `after-full.json`, `after-production.json`, `dependency-tree.log`, and `smoke.log`.

The original checkout remained on `integration/frontend-backend` with its index empty and its unrelated lockfile edit byte-for-byte intact. Backend source, SQL, Docker configuration, workflow, and tests have no changes relative to the verified implementation. The Go and PostgreSQL checks are required on the candidate's remote CI run. The Go API has no production authentication or authorization, and the Compose stack remains scoped to local development.

## Candidate and publication status

| Item | Result |
| --- | --- |
| Published release candidate | `35946d835dfcfd793f91540bc1298ee42b7cfafe` on `release/minimum-portfolio` |
| Verified parent commits | `86d4a2d6a7e8e3118e54b74194da6cd93bcebb6a` and `afcce96838b12e4c5fd8a3718400cc1e7ba2cb03` |
| Audited staged diff | 15 approved paths, SHA-256 `e5aad522fbaa075ef33671191014ef590af8ff8b676cba0a20eefdc3faaded66` |
| Normal push | Completed by the owner. The remote branch and PR head both resolved to the exact candidate SHA. |
| Pull request | [PR #5](https://github.com/noppharat2784/nexus-inventory/pull/5), `release/minimum-portfolio` → `main`, open for final owner review. |
| Candidate push CI | [Run 53135654611](https://github.com/noppharat2784/nexus-inventory/actions/runs/53135654611), success on `35946d835dfcfd793f91540bc1298ee42b7cfafe`. |
| PR test-merge CI | [Run 53135744879](https://github.com/noppharat2784/nexus-inventory/actions/runs/53135744879), success on GitHub's synthetic merge SHA `a775653deca5acf6b7577fcff6233ab52311d75d`. |

The fetched synthetic merge has parents `afcce96838b12e4c5fd8a3718400cc1e7ba2cb03` (main) and `35946d835dfcfd793f91540bc1298ee42b7cfafe` (candidate). Its tree matches the candidate tree exactly (`d26a20fc01544b4e9e3f0ac97db232cbd66e0f62`).

Both runs checked out the stated SHA. Jobs [164541774338](https://github.com/noppharat2784/nexus-inventory/actions/runs/53135654611/job/164541774338) and [164542053500](https://github.com/noppharat2784/nexus-inventory/actions/runs/53135744879/job/164542053500) completed successfully. In each, checkout, Go setup, PostgreSQL health and ownership bootstrap, vet, race-enabled unit tests, tagged race-enabled PostgreSQL integration tests, and the API image build passed. An independent read of each job log matched all 17 required named PostgreSQL pass events and found zero test-level skip events. Both build logs confirmed the `nexus-api:ci` image tag.

Sanitized excerpts observed in both job logs:

```text
postgres service is healthy.
go version go1.26.5 linux/amd64
Verified 17 required PostgreSQL test passes and no skipped tests.
#15 naming to docker.io/library/nexus-api:ci done
```

The Engineering Owner subsequently approved the merge. The final main-branch result is recorded in [G05-03 Final Publication Verification](G05-03_FINAL_PUBLICATION.md).

## Original advisory triage

The following records the pre-remediation audit. Findings and recommended versions in this section describe that baseline; the accepted remediation report records the actual updates.

## Dependency audit

Ran `npm audit --json` and `npm audit --omit=dev --json` against the frontend manifest and lockfile exported from verified commit `86d4a2d6a7e8e3118e54b74194da6cd93bcebb6a` into an isolated directory. Both commands exited 1 with findings. The full audit found **11 affected package records** (2 critical, 5 high, 4 moderate). The production-filtered audit found **5** (1 critical and 4 high). These counts include packages flagged through an affected dependency and can group multiple advisories under a single package.

Vite appears in the production-filtered audit through the runtime-declared `@tailwindcss/vite` peer edge. This is dependency-resolution evidence. Its affected development-server code runs in the tooling process, outside the Compose Go/PostgreSQL containers and the compiled static UI.

| Package and locked version | Severity and dependency path | Applicability and proposed remediation |
| --- | --- | --- |
| `vite` 8.3.0 | Critical aggregate. Direct dev dependency and peer from `@tailwindcss/vite` and `@vitejs/plugin-react`. Included in production-filtered results through the Tailwind peer. | README invokes the affected server. The critical advisory requires network exposure; editor findings include Windows-specific behavior. Upgrade to 8.3.7 or a later patched 8.3 release and re-audit. The reported 8.3.0–8.3.2 findings also cover custom middleware and file-serving behavior. [Vite RCE](https://github.com/advisories/GHSA-p4f5-76q4-ffq7), [editor escaping](https://github.com/advisories/GHSA-698v-4r3x-3vcv), [editor flags](https://github.com/advisories/GHSA-r825-w8mm-5pxw), [Windows editor](https://github.com/advisories/GHSA-587h-7wmj-h5pm), [middleware](https://github.com/advisories/GHSA-9jrq-w75r-8gcw), [file serving](https://github.com/advisories/GHSA-rq7h-c2jc-7f22), [Wasm file exposure](https://github.com/advisories/GHSA-vfpm-58rq-9qcg). |
| `cross-spawn` 7.0.6 | Critical aggregate. Dev transitive through `eslint`. | Windows lint tooling carries the affected dependency. The lint script invokes ESLint with a fixed argument, and no application path passing untrusted spawn arguments was found. Refresh the compatible transitive resolution to 7.1.1 and recheck Windows lint. [Batch execution](https://github.com/advisories/GHSA-ghv9-86vm-4v8m), [argument injection](https://github.com/advisories/GHSA-m6qr-m48x-3xhh), [command injection](https://github.com/advisories/GHSA-w3gc-668g-rf8f). |
| `react-router` 7.18.4 | High. Runtime transitive through `react-router-dom`. | The SPA uses declarative routing, with no React Router SSR document handler or route-manifest endpoint. No application path invoking its Turbo Stream decoder on external input was found. Upgrade both router resolutions through `react-router-dom` 7.18.5. [SSR advisory](https://github.com/advisories/GHSA-2rq8-3rm6-2w8f), [deserialization advisory](https://github.com/advisories/GHSA-qhgm-jj2j-75wj). |
| `react-router-dom` 7.18.4 | High. Direct runtime dependency, flagged through `react-router`. | Browser routing is active. The same affected Router paths and remediation assessment apply. |
| `es-toolkit` 1.52.0 | High. Runtime transitive through `recharts`. | Charts use the parent library. No application call passing external data to the affected compatibility template API was found. Refresh the compatible resolution to 1.53.1. [Advisory](https://github.com/advisories/GHSA-mc5p-3gj7-h877). |
| `source-map-js` 1.2.1 | High. Transitive through `@tailwindcss/vite` → `@tailwindcss/node` and `postcss`. Production audit includes the build dependency. | Relevant when tooling processes untrusted source maps. No browser or Go API input path to the map parser was found. Refresh to 1.2.2 within the parent ranges and recheck the build. [Advisory](https://github.com/advisories/GHSA-68fv-2mgg-jv7q). |
| `zod` 4.6.5 | High. Dev transitive through `eslint-plugin-react-hooks`, also a peer of `zod-validation-error`. | The dependency participates in lint tooling. The affected validation of oversized collections has no identified application request path. Refresh to 4.6.6 and recheck lint. [Advisory](https://github.com/advisories/GHSA-mrhx-c7xc-m3w5). |
| `minimatch` 10.2.6 | Moderate. Dev transitive through `eslint` directly and through `@eslint/config-array`. | Affects lint glob processing. The recorded patched floor for both findings is 11.0.8, outside the locked parent ranges. Prefer compatible parent updates and test lint behavior before accepting a major transitive override. [Resource use](https://github.com/advisories/GHSA-g3hv-75wg-m249), [pattern escaping](https://github.com/advisories/GHSA-c859-jr93-m5j4). |
| `@eslint/config-array` 0.23.5 | Moderate. Dev transitive through `eslint`, flagged through its `minimatch` dependency. | Same lint scope. Upgrade through a compatible parent release that selects a patched matcher. |
| `eslint` 10.10.0 | Moderate. Direct dev dependency, flagged through `minimatch`. | Same lint scope. Select a compatible ESLint update that resolves both matcher paths and verify lint. |
| `semver` 6.3.1 | Moderate. Dev transitive through `@vitejs/plugin-react` → Babel core and its compilation-target helpers. | Build-time version range parsing. No application request path was identified. Refresh the compatible resolution to 6.3.2. [Advisory](https://github.com/advisories/GHSA-rfgr-cjwv-66j6). |

The npm registry returned each proposed patch version. No patch was installed during the initial triage. Start with a targeted Vite update and a compatible `cross-spawn` lock resolution for the Windows workflow. Apply compatible patch-only changes for the other high-severity records where practical and document residual applicability. Test on a clean copy of the verified lockfile, then rerun both audits, frontend tests, Windows lint, and the frontend build before evaluating publication. Preserve the unrelated local lockfile edit separately.

Initial triage audit JSON was retained locally in the ignored directory `tmp/g0502-audit-f1e2db913e47407e805383a69241c202/`. SHA-256 for `audit-full.json` is `3dbfbd7bd6560f386a538a969182f291d7e0599414d87a3753d2a23b24bf9682`. SHA-256 for `audit-production.json` is `9713c6af484bb65824d8e0e450eb4989cf811300f073ff2cf9aa37a7fe9993d4`.
