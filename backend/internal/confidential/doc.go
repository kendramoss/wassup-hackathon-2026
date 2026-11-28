// Package confidential is the trusted core of default-on product privacy. It
// compiles case data into a sanitized projection that carries only random
// opaque tokens, keeps the token-to-value maps sealed and bound to their
// case-version context, and restores originals only across a separate,
// authorised human boundary. It is a library: nothing in the server, MCP,
// providers or frontend calls it yet, and importing it activates nothing.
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
// Nothing here is a claim of anonymity or of complete detection: see
// DEPENDENCIES.md for measured limits.
package confidential
