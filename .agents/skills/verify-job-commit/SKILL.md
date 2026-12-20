---
name: verify-job-commit
description: Check FumiLoom job cancellation and artifact publication under every bounded ordering at commit. Use when changing application/jobs.go worker finalization, Cancel, Status, Artifact or the manager lock.
---

# Job cancellation at publication

A successful cancellation before the worker commits must keep the book unavailable, and a completed book must remain available when a late cancellation is rejected.
A broken ordering could expose a manuscript that its owner successfully canceled.

## Run from the checkout root

```sh
python3 .agents/skills/verify-job-commit/check.py
```

Use local Go 1.26.x and Python 3.9+ (reproduced with Go 1.26.0 and Python 3.12.3 on Linux). No downloads or third-party modules. Expect exit 0 and `PASS: 71 commit schedules`. The helper builds a temporary Go test overlay against the **working tree**, disables test caching and removes the overlay on exit. No service or real book is needed.

## Coverage and sync

Last reviewed against **4cde5837699088bace36fe1fad574e167845afd9**. Before relying on a pass, review drift including local edits.

```sh
git diff 4cde5837699088bace36fe1fad574e167845afd9 -- application/jobs.go application/jobs_test.go docs/adr/0008-ecosystem.md
```

[ADR 0008](../../../docs/adr/0008-ecosystem.md) defines the ordering. The [scheduler](commit_schedule_test.go) uses [testManager and manuscript](../../../application/jobs_test.go) to start one real Manager and submit a synthetic plaintext-to-txt conversion per schedule. Review these boundaries in [application/jobs.go](../../../application/jobs.go).

| Event | Production code and observable contract |
| --- | --- |
| Setup | NewManager, Submit and worker stage one job, install j.cancel and enter Running. execute writes and closes the private file, then cleans inputs. |
| F | execute acquires m.mu, checks ctx.Err(), sets the artifact only on success and calls jobRecord.finish before unlocking. The overlay pauses immediately before this lock and signals after execute returns to worker. |
| C | Manager.Cancel uses lookup under m.mu. Running signals the context, Canceled accepts repeats, Completed returns ErrConflict. |
| A | Manager.Artifact uses lookup under m.mu. Only Completed yields a reader. Otherwise expect ErrNotFound. Close each successful reader immediately. |
| Observation | Manager.Status under m.mu after each event must show Running until F, then Canceled if C preceded F, otherwise Completed. Only Completed carries artifact metadata. |

The checker enumerates every word with exactly one F, zero to two Cs and zero to two As, shortest first. These 71 orders cover the shared-lock decisions in this window. Reader Close is a separate operation with no intervening scheduled call. The worker runs the real code, including its final context check. Channel probes control timing without deciding who wins.

Assume successful I/O, no expiry or shutdown, one worker and one otherwise successful job. This does not cover queued cancellation, mid-conversion writes, deletion, held leases, multiple jobs, transport behavior, data races or all Go runtime interleavings. If a decision moves outside the lock or can yield halfway, split that event and revisit the enumeration before claiming coverage.

## Diagnose and maintain

Read the first failing subtest name left to right. For example, `CF` means Cancel returned success while Running, then execute finalized. A Completed result with metadata is a publication bug if those steps are still reachable. Check the lock, context and public return values against the trace. Report the shortest reproducer and harm. Preserve unexpected failures until reviewed. Build errors, unmatched anchors, timeouts and missing schedules require investigation before drawing a product conclusion.

Exercise the negative control and then run the clean command again.

```sh
python3 .agents/skills/verify-job-commit/check.py --mutant
python3 .agents/skills/verify-job-commit/check.py
```

The first command deliberately exits nonzero. Require the specific failure `CF: want canceled, got completed (artifact=true, error=<nil>)`. It replaces `err = canceled` with `_ = canceled` only in the temporary copy of execute. A generic error or a surviving mutant invalidates the control. The second command must reproduce the unmodified baseline.

For intended contract changes, review the ADR and affected functions, update [overlay anchors](check.py), schedule bounds, expected outcomes and negative control together. Run both checks and the applicable AGENTS.md gates. Advance **both** sync hashes only after confirming the check describes the new committed code. Never advance them solely because tests pass.
