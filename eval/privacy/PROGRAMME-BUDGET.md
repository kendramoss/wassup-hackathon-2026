# Shared programme budget coordinator

This replaces the legacy sum/append helper's writer implementation under the user's explicit Option 2 authorization. **It does not authorize model calls by itself.** The installed programme authorization remains false until independent code review and the separate study/pricing gates are satisfied. No real reservation, charge or model call was made during implementation.

## One writer protocol for future paid callers

The existing helper name and `total` / `add <usd> <note>` syntax remain. `total` retains four-decimal reporting; status and transactions use conservative exact nano-USD. Existing ledger bytes, including prior signed historical corrections and old long floating-point spellings, are preserved verbatim. The signed historical total is imported exactly and rounded UP once to nano-USD. New negative credits are rejected; the ceiling remains 1,000 USD.

`add` remains **legacy historical reporting only**, not reserve-before-call authorization. It shares the same atomic cap with outstanding reservations and may refuse an unaffordable report. A future paid caller MUST NOT spend first and then assume `add` granted permission. Retired/manual experiment paths that do not reserve before HTTP must not be invoked for new programme work. Software cannot undo an external call made by a caller that bypasses the guard; such incidents require explicit reconciliation, not a fabricated under-cap pass.

The current study raw gateway uses `studyProgrammeHelper`, not the local arithmetic fake. That bridge verifies the exact programme identity, writer protocol, fixed ceiling, reviewed coordinator hash and active review authorization, then reserves before each raw attempt and links its financial reservation ID to the captured attempt. It durably marks the attempt sent before HTTP. Missing/changed/disabled authority refuses before the wire. This bridge is tested with the actual coordinator against temporary ledgers only.

## Transaction and ownership semantics

- A persistent advisory lock (never deleted) coordinates all commands across processes. SQLite uses immediate transactions and FULL synchronous durability for the authoritative reservations/events. Coordinator files are private, owned regular files; symlinks are refused.
- The original JSONL remains the compatible history mirror. Baseline prefix length/hash is fixed at coordinator initialization. Settled events are committed to SQLite before their exact JSONL mirror rows are appended and fsynced. A missing entire mirror append is recovered exactly once. Altered prior history, unexpected direct appends or partial/corrupt rows fail closed; no automatic truncation or repair erases history.
- Each reservation is bound to the observed caller process UID/PID/start identity, not an owner string supplied in JSON. CLI helper subprocesses observe the actual parent process. The persistent study process therefore owns reserve/mark-sent/settle/release calls. Arbitrary separate shell-substitution processes are not a durable ownership session.
- `reserve` holds a strictly positive worst-case amount before the attempt; spent plus all reserved/sent amounts cannot exceed the cap. `mark-sent` is a one-use owner-bound transition that rechecks current review authorization. A sent reservation cannot be released or settled as free. A zero-cost pre-send cancellation can settle or release while still reserved.
- `settle` is idempotent only for the identical already-settled amount; a different amount/refund or amount above the reservation refuses. Normal settlement/release can finish bookkeeping after review authorization is withdrawn, but withdrawal blocks new reservations and sent transitions.
- `incident` is exceptional accounting for an owned sent attempt, not spending permission. It records at least the held worst case, retaining a higher known bill even above the programme ceiling, and atomically installs a persistent shared halt. Status then reports `halted=true` and `calls_authorized=false` regardless of the review sidecar. New reserves and already-held unsent attempts refuse across processes/restarts. The exact same incident amount/reason is idempotent; conflicting retries and normal settlement/refund refuse. Billing-header overruns are handled even on non-2xx or unreadable responses; usage-bound and invalid billing metadata incidents conservatively charge at least worst. The normal 1,000 USD reservation ceiling never changes. There is no automatic incident-clear command.
- No reservation expires into an automatic refund. If its owner dies, an explicitly requested uncertainty reconciliation may only charge the full reserved worst case; it cannot refund or interfere with a still-live owner.

The coordinator's ownership is an operating-system process boundary, not a new human credential. No gateway keys, endpoint locations or credential-file paths are part of the ledger protocol or its output.

## Command schemas

The wrapper supplies its fixed existing ledger binding. Financial commands accept closed JSON on stdin, never caller-provided ledger or owner fields:

```text
status                 -> programme identity, exact totals, review status and coordinator hash
reserve                <- {worst_usd, run_id, cell_id}
mark-sent              <- {reservation_id}
settle                 <- {reservation_id, actual_usd}
incident               <- {reservation_id, actual_usd, reason}
release                <- {reservation_id}
reconcile-uncertain    <- {reservation_id}  # dead owner only, full worst-case charge
```

The sidecar authorization binds the programme identity, exact coordinator code hash, review receipt and unchanged ceiling. Installation creates it disabled. Do not change it to true merely to make a test or study proceed. Temporary-ledger tests create synthetic authorization solely for their own fixtures.

## Verification and installation boundary

Tests cover ten concurrent requester processes without overdraw, distinct process ownership, double settlement, release, dead-owner uncertainty, durable sent state/replay/refund denial, review withdrawal, mirror recovery, historical float/credit compatibility, tamper/symlink refusal and closed owner schemas. All mutations in tests use temporary ledgers. The original helper and history were backed up privately before the outside-checkout helper/module upgrade; original spending bytes were independently hash-compared unchanged.

A later coordinator source correction changes its code hash and invalidates prior authorization automatically. The installed companion must exactly match the reviewed tracked source. Recheck real programme totals immediately before any paid study; prior snapshots are not reservations. Real model pricing, maximum raw attempts/tokens, clean code and committed development selection remain separate scientific admission requirements.
