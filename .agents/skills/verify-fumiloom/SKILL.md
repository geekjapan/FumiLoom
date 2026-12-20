---
name: verify-fumiloom
description: Verify FumiLoom's real CLI after changes to manuscript inspection, validation, strict diagnostics or EPUB, HTML and JSON conversion. Capture reproducible command and artifact evidence.
---

# Verify FumiLoom

Read [the feature map](features/README.md) before selecting journeys. Run commands from the repository root on Linux or macOS with Go 1.26.x and Python 3.9+ on PATH. Use the checkout's synthetic fixture only.

## Launch

```sh
.agents/skills/verify-fumiloom/verify.py doctor
```

Each invocation builds once with `GOWORK=off GOTOOLCHAIN=local GOPROXY=off go build -o "$scratch/fumiloom" ./cmd/fumiloom` in the checkout, copies testdata/lantern.txt into a fresh private work directory alongside the binary and runs doctor. Each CLI action has its own session and PTY for stdin, with stdout and stderr captured separately. No server, tokens, ports or database. Concurrent invocations use independent directories. Teardown is automatic.

## Doctor

When anything looks off, run the launch command first. The read-only CLI probe runs the freshly built binary's `version` and `formats`. Require exit 0, a fumiloom banner, an aozora reader and an epub writer. Inspect version.stdout and formats.stdout in the printed directory. A missing PASS means the run did not complete successfully. Check the local toolchain and PTY access before retrying.

## Drive

```sh
.agents/skills/verify-fumiloom/verify.py inspect
.agents/skills/verify-fumiloom/verify.py validate
.agents/skills/verify-fumiloom/verify.py convert
```

Run every mapped path relevant to the change. The helper executes the public commands in each recipe and checks their results. Follow AGENTS.md and docs/TESTING.md for additional gates. Go API, batch, Studio, REST and MCP need separate coverage. See docs/BATCH.md, scripts/m6_verify.py and scripts/m6_studio.py for those journeys.

## Evidence

The first line gives the private proof directory under Python's temporary root (normally /tmp/fumiloom-proof-FEATURE-RANDOM). Keep its path with the feature ID. Each action records .argv, .stdout, .stderr and .exit. Check files.json for final scratch contents, PASS for completion and book.* plus repeat.* for conversion. Review partial logs and report any failed or missing step. Copy the directory to durable storage if needed before OS temporary-file expiry.

Drive real entry points, record actions and resulting state, and reopen outputs independently. Only mock an external system at an existing production boundary. For dry runs verify skipped effects directly, including file listings or network observations where relevant. Never attach private manuscripts or credentials. These journeys do not establish EPUBCheck conformance, rendering or network isolation.

## Cleanup

The helper waits for each child and removes its own build directory and fixture on success or exception. PASS is written after teardown. After a hard interruption, remove only a confirmed abandoned build directory belonging to this invocation. Never kill by name or delete the proof directory. Confirm the recorded files still exist after exit.

## Helpers

[verify.py](verify.py) accepts exactly one of the four commands above. Conversion also invokes the repository's scripts/check_outputs.py on the saved copies.
