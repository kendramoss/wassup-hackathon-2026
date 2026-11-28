// Package confidential is the trusted core of default-on product privacy. It
// compiles case data into a sanitized projection that carries only random
// opaque tokens, keeps the token-to-value maps sealed and bound to their
// case-version context, and restores originals only across a separate,
// authorised human boundary. This package is the core library. The raw-send
// guard, scoped caches, key and readiness wiring live in package enforce, the
// production Store in package txstore; the product workflows, MCP and media
// callers that must bind their operations are still to be integrated.
//
// # Units
//
//   - policy and scope (scope.go): Policy, Policies, Scope, Principal,
//     Purpose, Authorizer. A Scope is tenant + case + source + source version
//   - policy version. Policies are registered by the server; a request can
//     only name one.
//   - detection (detect.go, normalize.go, ner.go): Detector finds spans with
//     patterns and checksums, field roles, legal-suffix names, the case's own
//     Inventory and the optional local NER. Escaped and Unicode input is
//     normalised with a map back to source bytes. Legal atoms (countries,
//     tariff codes and editions, citations, amounts) shield only spans lying
//     entirely inside them.
//   - vocabulary (vocab.go): Vocab mints random 130-bit tokens, stable per
//     (class, normalised value) within one context and append-only; View is
//     an immutable snapshot that concurrent votes share.
//   - projection (projection.go): Projector turns text, domain.Product and
//     domain.Case into projections. Typed fields are validated as atomic
//     values; plant ids and names are tokenized and every graph reference is
//     rewritten to match.
//   - lifecycle (service.go, store.go): Service seals one record per case
//     version with envelope.Sealer, uses compare-and-set through Store, and
//     grants separate short Leases. A lease expiring never touches the
//     vocabulary.
//   - restoration (service.go): RestoreText, RestoreProduct and RestoreCase
//     work only for PurposeHuman, which the Authorizer must also grant.
//
// # What a later caller must do
//
// Wire a Store adapter (run confidentialtest.RunStoreSuite against it), an
// Authorizer derived from the verified principal (never a header), a
// dedicated privacy master key, the policy registry and a clock. Pass model
// guards a View (never the Service restore methods) and call View.CheckTokens
// on model output and tool arguments. Compile with Service.Compile; open the
// lease again with OpenLease immediately before each send.
//
// # Views, identity and history (responsibilities of the caller)
//
// Compile and OpenLease return a View that may check tokens (CheckTokens),
// look a value up for its token and find known raw values in text (FindKnown,
// offsets only). It cannot return an original. ContextRef and
// ContextRef.CacheNamespace give a value-free identity for cache keys;
// Service.OpenContext must be called before any cache hit is served, because
// the namespace alone does not reflect deletion, a newer source version, a
// policy change or authorization.
//
// A View covers ONE case-version context. A case with several sources, or a
// conversation that spans a source edit or policy change, holds tokens from
// several contexts, and CheckTokens against one View will reject the others.
// Tokens from different contexts are never merged here. The caller that owns
// multi-source or multi-turn state must (a) re-project history it still wants
// the model to see through the new context with Projector.Text, starting from
// stored originals it can only obtain through the human-authorised restore
// path or from the original source, never from model output, and (b) keep one
// View per source and check each token against the View of the source that
// minted it. Projector.Text refuses token-shaped input the context did not
// mint (ErrUnknownToken), so stale history cannot slip through unconverted.
//
// Functional identifiers (operation groups, trade-agreement codes) are
// preserved only if registered with Projector.AllowFunctionalIDs from the
// planner template; an unregistered value is scanned as free text.
//
// Nothing here is a claim of anonymity or of complete detection: see
// DEPENDENCIES.md for measured limits.
package confidential
