# G05-03 Final Publication Verification

**Status — Minimum Portfolio Release complete.**

## Merge identity

| Item | Result |
| --- | --- |
| Repository | [noppharat2784/nexus-inventory](https://github.com/noppharat2784/nexus-inventory) |
| Pull request | [PR #5](https://github.com/noppharat2784/nexus-inventory/pull/5), approved and merged into `main` |
| Approved head | `35946d835dfcfd793f91540bc1298ee42b7cfafe` |
| Pre-merge CI | [Candidate push](https://github.com/noppharat2784/nexus-inventory/actions/runs/53135654611) and [PR test merge](https://github.com/noppharat2784/nexus-inventory/actions/runs/53135744879) both completed successfully |
| Final main commit | [`d918075abe2e258238d6147f57fe248b73d49ece`](https://github.com/noppharat2784/nexus-inventory/commit/d918075abe2e258238d6147f57fe248b73d49ece) |
| Merge parents | Prior main `afcce96838b12e4c5fd8a3718400cc1e7ba2cb03`, then approved head `35946d835dfcfd793f91540bc1298ee42b7cfafe` |
| Tree | `d26a20fc01544b4e9e3f0ac97db232cbd66e0f62`, identical to the approved candidate |
| Post-merge CI | [Run 53156279215](https://github.com/noppharat2784/nexus-inventory/actions/runs/53156279215), push on `main`, completed successfully |

GitHub reported the PR mergeable and its head unchanged before accepting the normal merge request with the exact expected head SHA. A fetch confirmed the new remote main tip and its two parents. Comparing the merged tree against the approved commit produced an empty diff.

## Main-branch CI evidence

[Job 164606490413](https://github.com/noppharat2784/nexus-inventory/actions/runs/53156279215/job/164606490413) checked out the final main SHA. Runner setup, PostgreSQL initialization and readiness, Go setup, vet, race-enabled unit tests, test database ownership bootstrap, race-enabled PostgreSQL integration tests, and the Docker image build each succeeded. The cleanup steps completed successfully.

The job's JSON logs contained a separate pass event for every one of the 17 named PostgreSQL tests required by the committed workflow. There were zero test-level skip events. The capacity test recorded 10 successful reservations, 40 insufficient-stock rejections and zero unexpected errors. Sanitized log excerpts:

```text
postgres service is healthy.
go version go1.26.5 linux/amd64
Verified 17 required PostgreSQL test passes and no skipped tests.
#15 naming to docker.io/library/nexus-api:ci done
```

## Markdown follow-up

The final README and G05-02 publication report contain a few UTF-8 punctuation sequences rendered as Windows-1252 characters. The review patch restores the intended subtraction symbol, separators, arrows, and range punctuation on seven lines across the two files. `git apply --check --no-index` passed against exact copies of the published blobs. The patch is kept separately at `tmp/g0503-markdown-review/G05-03_MARKDOWN_ENCODING.patch` for review.

The original integration checkout and unrelated frontend lockfile edit were preserved. The original lockfile SHA-256 remains `55c6087052a65ed724f3d13a8c100265b8fb30005ecf0396ccc58f0c77b071ad`. The evidence report is local to the release worktree. No correction commit or release tag was created.
