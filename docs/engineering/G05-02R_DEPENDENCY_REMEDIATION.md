# G05-02R Targeted Dependency Remediation

**Status — Ready for independent remediation review.** The isolated candidate resolves every high and critical finding reported against the baseline. It remains unpublished.

## Candidate and preservation

The candidate is under the ignored `tmp/g0502r-candidate/` directory, exported from commit `86d4a2d6a7e8e3118e54b74194da6cd93bcebb6a`. Comparing all 207 tracked archive entries byte-for-byte found exactly two changed files in the candidate, `frontend/package.json` and `frontend/package-lock.json`. Backend logic, schema, Docker files, tests, CI guard, and accepted engineering evidence match the baseline archive.

The original checkout retains its separate lockfile edit. Its SHA-256 was `55c6087052a65ed724f3d13a8c100265b8fb30005ecf0396ccc58f0c77b071ad` before and after remediation. The original index remains empty.

## Dependency changes

The manifest raises the Vite range from `^8.3.0` to `^8.3.7` and the React Router DOM range from `^7.18.4` to `^7.18.5`. Scoped npm resolution updated the affected transitive packages. The lock changes 28 existing records including its root metadata, adds 13 records, and removes none. Vite 8.3.7 requires newer PostCSS and Rolldown ranges. The lock includes their dependencies and Rolldown's platform and WASM bindings. The candidate retains the unchanged Router dependency `set-cookie-parser` at 2.7.2 and preserves unrelated peer metadata. There are no dependency overrides, forced installations, or peer-dependency bypass flags. The review ZIP contains the exact unified diff.

| Package | Before → after | Installed path and advisory status |
| --- | --- | --- |
| `vite` | 8.3.0 → 8.3.7 | Direct dev dependency and deduplicated peer of Tailwind's Vite adapter and the React plugin. Cleared GHSA-p4f5-76q4-ffq7, GHSA-587h-7wmj-h5pm, GHSA-698v-4r3x-3vcv, GHSA-r825-w8mm-5pxw, GHSA-9jrq-w75r-8gcw, GHSA-rq7h-c2jc-7f22, GHSA-vfpm-58rq-9qcg. |
| `cross-spawn` | 7.0.6 → 7.1.2 | Through ESLint. Cleared GHSA-ghv9-86vm-4v8m, GHSA-m6qr-m48x-3xhh, GHSA-w3gc-668g-rf8f. |
| `react-router-dom`, `react-router` | Both 7.18.4 → 7.18.5 | The direct runtime package selects the same patched Router version. Cleared GHSA-2rq8-3rm6-2w8f and GHSA-qhgm-jj2j-75wj, including the inherited router-dom finding. |
| `es-toolkit` | 1.52.0 → 1.54.0 | Through Recharts. Cleared GHSA-mc5p-3gj7-h877. |
| `source-map-js` | 1.2.1 → 1.3.0 | Through Tailwind's Node adapter and Vite → PostCSS. Cleared GHSA-68fv-2mgg-jv7q. |
| `zod` | 4.6.5 → 4.6.7 | Through the React Hooks ESLint plugin and as a peer of its validation error dependency. Cleared GHSA-mrhx-c7xc-m3w5. |
| `semver` | 6.3.1 → 6.3.2 | Through Babel core and its compilation-target helper under the React Hooks ESLint plugin. Cleared GHSA-rfgr-cjwv-66j6. |
| `minimatch` | 10.2.6 → 10.2.6 | Dev-only through ESLint 10.10.0 directly and through `@eslint/config-array` 0.23.5. GHSA-g3hv-75wg-m249 and GHSA-c859-jr93-m5j4 remain. |

## Audit comparison

Audits ran against the exported baseline and again after a clean install of the final lockfile on Windows with Node 24.19.0 and npm 11.17.0. Each returned valid npm vulnerability metadata. Counts are affected package records, including findings inherited through dependencies.

| Command | Baseline | Candidate |
| --- | --- | --- |
| `npm.cmd audit --json` | Exit 1. 2 critical, 5 high, 4 moderate (11 total). | Exit 1. 3 moderate, zero high or critical. |
| `npm.cmd audit --omit=dev --json` | Exit 1. 1 critical and 4 high (5 total). | Exit 0. Zero findings. |

Comparing the advisory IDs in the before and after JSON found no new IDs. The three remaining package records are `minimatch` and its two ESLint parents. The findings concern excessive resource use with attacker-supplied globs and incorrect matching after escaping. No production request path to these lint globs was identified. Run lint with reviewed configuration and trusted inputs. Both parent ranges cap minimatch at major 10, and the registry check found no newer release within either current parent range that selects a patched major 11. Leave this for compatible parent updates and lint regression checks. [Resource-use advisory](https://github.com/advisories/GHSA-g3hv-75wg-m249), [escaping advisory](https://github.com/advisories/GHSA-c859-jr93-m5j4).

## Verification

| Check | Actual result |
| --- | --- |
| `npm.cmd ci` | Exit 0 from the final candidate lockfile. |
| `npm.cmd test` | Exit 0. Five frontend tests passed. |
| `npm.cmd run lint` | Exit 0. |
| `npm.cmd run build` | Exit 0. Vite reported the bundle-size warning. |
| Targeted `npm.cmd ls --all` | Exit 0. Installed versions and dependency paths matched the table. |
| Vite mock mode on Windows | Headless Chrome 159 verified that `/products` rendered the mock Keyboard row with no `/api/products` request. No uncaught page errors were observed. |
| Vite live mode on Windows | The isolated Compose API returned readiness HTTP 200 and created a product with HTTP 201. The browser received HTTP 200 through Vite's `/api/products` proxy and rendered the unique PostgreSQL-backed fixture. No uncaught page errors were observed. |

Both Vite instances explicitly bound to `127.0.0.1` and used separate available ports. The browser runner used the existing Vite entry point with the documented `VITE_DATA_SOURCE` settings. Browser tooling was installed outside the candidate frontend dependency tree. The live smoke test used unmodified Compose files with a unique disposable PostgreSQL 18.7 project. Its containers, network, and verified task-owned data volume were removed.

The ZIP contains the candidate manifest and lockfile, the exact patch, four sanitized audit results, and verification logs. The [G05-02 advisory context](G05-02_RELEASE_PUBLICATION.md) remains the record of the original publication hold. No merge, push, or publication was performed.
