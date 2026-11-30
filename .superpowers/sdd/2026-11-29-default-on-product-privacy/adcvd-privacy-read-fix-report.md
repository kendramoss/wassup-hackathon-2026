# AD/CVD privacy-bound read fix report

BASE 4d1f197185898de12c4d04a26d89992e75f8b848. HEAD: the commit that adds this report's files (see the final message; the SHA cannot be written into the commit it describes).

## Defect
In the privacy branch of `adcvdCaseScopeFirst`, the Screen/Read model calls ran under the read's own 2.5 s context. A call slower than that was cancelled before `putScreen`/`putRead`, so nothing was memoized and every GET repeated the same model calls.

## Change (backend/internal/httpapi/adcvd.go only)
- The privacy branch now calls `adcvdPrivacyScopeFirst`, which runs the check through the EXISTING `a.flights.do` (scoped single flight, `FlightKey`, `detachPrivacy` child lease, last-waiter grace). Key: `"adcvd:"+caseScopeKey(in)`, which `FlightKey` scopes to tenant, case, source version, policy and audience. No new job system, no new persistence, no peer SetStore dependency.
- `do` carries `map[string]any`, so the result is packed as `{"result": adcvd.Result}` and unpacked by type. Nothing is marshalled.
- Run (`adcvdPrivacyFill`): takes the existing `adcvdCaseFills` turn (concurrency 1, `caseScopeCacheOf(sf).fills`), under one `adcvdCaseWithin` (120 s) budget that includes waiting for the turn; the request's `privacyState` is removed from the run context; the closure holds only the already minimized snapshot-derived `in`. `caseScopeRun` is unchanged. Each model send and memo `Put` still re-validates the child lease (existing `enforce` behavior).
- Waiting: the reader waits at most `adcvdCaseWait` (2.5 s). On timeout, error, cancel or failure it gets `caseScopePending` (no model call; parts needing a reading are marked "Still being checked...").
- Before a finished answer is returned, the run validates its own child lease (`FlightKey`), and the reader validates its own operation (`FlightKey` on its ctx), so a joiner whose principal, source or policy went stale gets pending, not the shared answer.
- Fail closed: no flights, nil or refusing scope, no privacy runtime, or a run whose operation is not a detached child (the synchronous fallback inside `do`) returns pending with zero model calls. The default production composition therefore never repeats slow raw calls without a lease.
- The request's operation `End` does not end the child lease; the child's `finish()` runs on every run exit.
- Non-privacy reads and the shared `caseScopeCache` are untouched.

## Copy (frontend/src/lib/copy.ts, one assertion in frontend/scripts/privacy-source.test.mjs)
- Retention: "Other cached predictions and precedent-check results, which are not linked to a check's privacy context, are stored separately and are not removed by deleting the check." and "purges the caches derived from that privacy context (such as readings of its parts)".
- Data location: back to main's hedge ("is intended to store ... Firestore", processor "intended to be Gemini on Google Cloud Vertex AI"); no unconfirmed hosted-location promise.

## Lifecycle proof (real enforce runtime, real stored leases in MemKV, barrier model, no external calls)
adcvd_privacy_read_test.go:
1. First read returns pending while the model is held; after the request ended exactly 1 lease (the child's) is held; after the barrier opens the memo holds screen+read, 0 leases remain, 2 model calls; the next read returns the finished answer with no new model call.
2. 5 concurrent reads of one case start 1 flight and 2 model calls.
3. Different tenant, different case and model audience of the same case start separate flights; only 1 model call is in flight at once (limiter).
4. Version bump or deletion mid-read: no replayed possible-exposure answer, the reading after the change is not memoized, the check ends (lease released on version bump).
5. A check queued behind another is cancelled after its last reader leaves, makes no model call, and does not disturb the running one.
6. Model error and an expired 120 s budget (shortened by the existing variable) release the lease and the limiter turn; the next case then completes.
7. No scope, no flights, or scope refused: pending, 0 model calls, 0 leases.
Timing uses only barriers and the existing shortened-variable seams; the only timeouts in tests are 20 s guards that turn a hang into a failure.

## Receipts (full logs with EXIT lines in this directory, adcvd-privacy-read-fix-*.log)
- red: build failure fix, then red2: 8 failing tests against the old code (one model call per read without a scoped flight, no flight started, replayed answers).
- green1/green2-race: new tests pass, `-race -count=3`, EXIT=0.
- vet: `go vet ./internal/httpapi` EXIT=0.
- focused2-race: `-race -run 'ADCVD|PrivacyRead|PrivacyQueued|PrivacyFill|Detached|CancelledParent|PlanFlight|Flight'` EXIT=0.
- focused-race (first attempt, `-run Privacy` broad under -race) hit the 400 s test timeout while TestPrivacySupplementalWorkflowUsesRealChatAndPlanner was 25 s in; no failure was reported before it. It was replaced by focused2-race and the non-race broad run below.
- privacy-broad: `-run Privacy|Case` without race, 132 s, EXIT=0.
- frontend: `node --test scripts/privacy-source.test.mjs` 5 pass.
Go env: UNDE_SKIP_CONTAINER_TEST=1, UNDE_CONTAINER_ENGINE=/usr/bin/false, GOFLAGS empty, GOENV=off, GOWORK=off, GOPROXY=off. Disk 12 GiB free before and after.

## Limits and disclosed behavior
- After the last reader leaves, a check may keep running for the existing flight grace (2 min) within its 120 s budget, spending model calls after the request ended. This is intended.
- Every case GET with a part that needs a reading starts or joins a flight, even when the readings are already memoized (a fast run, with one short child lease). There is no memo-only probe; adding one would change the adcvd package.
- Flights are in-process; a restart loses a running check and its memo, and the lease expires on its own.
- Two principals of one tenant on the same case, version and audience share one run (existing flight design).
- A deleted case keeps its sealed lease rows after the check ends (authority behavior on deletion, not changed here); the check's `finish()` still ran.
- Cross-policy joining was not tested separately; policy version is in the existing `FlightKey` namespace, covered in package enforce.
- A reader that was not the starter only gets the answer after its own operation re-validates; a result computed for others is never returned unvalidated.
- Independent review is required before CI or release. client/extractfacts files untouched; no push.
