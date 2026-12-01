// Package enforce is the runtime half of default-on product privacy. Package
// confidential decides what a safe projection is; this package makes sure
// nothing else ever reaches a model provider, an embedder or a cache.
//
//   - Guard (guard.go, request.go): an llm.Model and llm.Embedder wrapper that
//     goes directly over each RAW provider client, beneath metering, pacing,
//     retry, hedging and fallback. Every provider attempt is prepared against
//     the case-version context bound to its ctx: text, tool arguments, schemas
//     and tool results are projected into the context's vocabulary, tokens are
//     checked, known values are searched for as a backstop, and anything that
//     cannot be proven safe (unknown caller, media bytes, a stale or deleted
//     context, an unproven signature) is refused with a typed error that is
//     neither retryable nor fallback-eligible.
//   - Operation (op.go): the trusted envelope server code binds to ctx after
//     authentication and Compile. It names the principal, purpose and
//     case-version context; it is never read from a request.
//   - Caches (blobs.go, memo.go): ScopedBlobs namespaces and encrypts a
//     blob.Store per tenant/case/source version/policy version and re-checks
//     the context before every hit; Memo does the same for in-process caches.
//   - Runtime (runtime.go, keys.go): wires Service, store, key, policy,
//     guards and readiness, and fails closed when any of them is missing.
//
// # Required order for a product or MCP request
//
//  1. Rate limits, then the verified principal (httpapi.principalOf), never a
//     header and never the metering state.
//  2. Authorize the case from its visible header BEFORE reading or decrypting
//     any case field. The confidential.Authorizer must establish tenant
//     ownership, source-to-case membership, a server-minted source version and
//     the globally current policy version. Until it exists the runtime holds
//     PendingAuthorizer and denies every send.
//  3. Revalidate the source: the source version is current; a pending direct
//     upload has an authenticated tenant/owner scope and a bounded lifetime and
//     is attached to the case atomically.
//  4. Service.Compile(principal, scope, purpose, build): project the product
//     and case, registering the trusted functional IDs.
//  5. Runtime.BindCompiled (opens the STORED lease; the caller's Compiled is
//     not trusted) or, for a later turn, Runtime.BindContext (takes a new
//     bounded lease); defer Operation.End, which releases the lease and never
//     touches the saved vocabulary. Every engine, router,
//     verifier, planner, agent, cache, plan flight and idempotency call of the
//     request receives THIS ctx. A goroutine started from context.Background()
//     has no operation and fails closed.
//  6. Each provider attempt, cache write, memo write and flight/replay key
//     re-validates in full against the stored lease and the case; only cache
//     READS may reuse a validation up to two seconds old.
//  7. Output: a person gets Service.Restore* under PurposeHuman with a verified
//     case role; an MCP result is the sanitized view and never restored.
//  8. Case deletion and retention call Service.DeleteCase (tombstone first).
//
// Nothing here is a claim of anonymity or of complete detection. See the task
// report for the exact interfaces, ordering and limits.
package enforce
