package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/familycheck"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jurisdiction"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
)

// reservedSourceKeys are written only by the server from parsed bytes or from
// the stored source. A client value under any of these names is discarded at
// every entry, so table facts are always rebuilt from authenticated bytes.
var reservedSourceKeys = []string{"sheet_facts", "tables", "unreadable", "source_unreadable", "source_facts", "source_facts_status", "source_facts_cut"}

func stripReservedSourceKeys(m map[string]any) {
	for _, k := range reservedSourceKeys {
		delete(m, k)
	}
}

func sourceMediaFacts(prepared media.Prepared) string {
	var text strings.Builder
	text.WriteString(prepared.Text)
	for _, missing := range prepared.Unreadable {
		fmt.Fprintf(&text, "\nMISSING SOURCE TEXT: FILE %d PAGE %d: %s. Do not infer missing facts.\n", missing.File, missing.Page, missing.What)
	}
	return text.String()
}
func (a *api) savePrivacySource(r *http.Request, value any) (map[string]any, error) {
	op, ok := enforce.OperationFrom(r.Context())
	if !ok {
		return nil, confidential.ErrDenied
	}
	clean, err := a.privacyPrepared(r.Context(), value)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return nil, confidential.ErrAmbiguousEntity
	}
	sealed, err := a.d.Privacy.Service().SealArtifact(r.Context(), op.Principal(), op.Scope(), op.Purpose(), "source", string(b))
	if err != nil {
		return nil, err
	}
	ws, _ := a.principalOf(r).wsScope()
	ref, err := a.d.PrivacyAuthority.SaveUpload(r.Context(), op.Principal(), op.Scope(), sealed, ws)
	if err != nil {
		return nil, err
	}
	return map[string]any{"source_id": ref.ID, "expires_at": ref.Expires}, nil
}
func (a *api) uploadSource(w http.ResponseWriter, r *http.Request) {
	if !a.principalOf(r).Verified() {
		writeError(w, 401, "unauthorized", "sign in or use an API key to upload a private source", nil)
		return
	}
	var value map[string]any
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		files, name, family, hint, err := readSourceFiles(w, r)
		defer func() {
			for _, f := range files {
				clear(f.Data)
			}
		}()
		switch {
		case errors.Is(err, errMediaTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "invalid_input", err.Error(), nil)
			return
		case errors.Is(err, errMediaType):
			writeError(w, http.StatusUnsupportedMediaType, "invalid_input", err.Error(), nil)
			return
		case err != nil:
			a.fail(w, r, err)
			return
		}
		preparer, ok := a.d.MediaExtractor.(interface {
			PrepareMedia(context.Context, []extract.File) (media.Prepared, error)
		})
		if !ok {
			a.fail(w, r, &media.PrepareError{Code: media.CodeUnavailable})
			return
		}
		prepared, err := preparer.PrepareMedia(r.Context(), files)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if family != "" {
			if _, known := a.d.Templates[family]; !known {
				a.fail(w, r, fmt.Errorf("%w: family %q has no template; known: %s", domain.ErrInvalid, family, a.families()))
				return
			}
		}
		value = map[string]any{"facts": sourceMediaFacts(prepared), "name": name, "family": family, "unreadable": prepared.Unreadable}
		if _, known := a.d.Templates[hint]; hint != "" && known {
			value["family_hint"] = hint
		}
		sf := extract.ReadSheetFacts(r.Context(), files)
		tables, status := extract.BuildTables(r.Context(), files, prepared)
		if status != "" {
			// The typed tables are what protects the columns; a document whose
			// tables cannot be built is refused, never read as legacy text.
			writeError(w, http.StatusUnprocessableEntity, "invalid_input", "this document's tables are too large or cannot be read safely; split it into smaller files", nil)
			return
		}
		if len(tables) > 0 {
			if sf == nil {
				sf = &extract.SheetFacts{Sheets: []extract.SheetRead{}}
			}
			sf.Tables = tables
			if sf.HTS == "" {
				// A scanned or PDF parts list prints the code above its
				// table, not in a column (#1321).
				sf.HTS = extract.OCRNoteHTS(tables)
			}
		}
		if sf != nil {
			value["sheet_facts"] = sf
		}
	} else {
		if err := decode(w, r, &value); err != nil {
			a.fail(w, r, err)
			return
		}
		stripReservedSourceKeys(value)
		facts, _ := value["facts"].(string)
		if strings.TrimSpace(facts) == "" && value["product"] == nil {
			writeError(w, 400, "invalid_input", "facts or a product are required", nil)
			return
		}
	}
	out, err := a.savePrivacySource(r, value)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, 201, out)
}
func (a *api) extractSource(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if in["product"] != nil {
		writeJSON(w, 200, in)
		return
	}
	if a.d.Extractor == nil {
		writeError(w, 503, "internal", "product extraction is unavailable", nil)
		return
	}
	facts, _ := in["facts"].(string)
	name, _ := in["name"].(string)
	name = strings.TrimSpace(name)
	var sf *extract.SheetFacts
	if raw, ok := in["sheet_facts"]; ok {
		b, _ := json.Marshal(raw)
		sf = &extract.SheetFacts{}
		if json.Unmarshal(b, sf) != nil {
			sf = nil
		}
	}
	family, _ := in["family"].(string)
	family = strings.TrimSpace(family)
	familySource := ""
	if family != "" {
		familySource = "given"
	} else if sf != nil && sf.Family != "" {
		key := strings.ToLower(strings.TrimSpace(sf.Family))
		for id, t := range a.d.Templates {
			if strings.ToLower(id) == key || strings.ToLower(t.Name) == key {
				family, familySource = id, "file"
			}
		}
	}
	if family == "" && familySource == "" {
		if hint, _ := in["family_hint"].(string); hint != "" {
			if _, known := a.d.Templates[hint]; known {
				family, familySource = hint, "default"
			}
		}
	}
	familyReason := ""
	structuredName := name
	if structuredName == "" && sf != nil {
		structuredName = strings.TrimSpace(sf.Product)
	}
	_, structuredSheet, _ := sheetDraftWhy(sf, structuredName, family, nil)
	_, structuredOCR := ocrDraft(sf, structuredName, family, nil)
	if !structuredSheet && !structuredOCR && sheetMissesCountry(sf) {
		a.fail(w, r, fmt.Errorf("%w: no country column", domain.ErrInvalid))
		return
	}
	if family == "" && structuredSheet {
		if f := a.familyFromSheetGroups(sf); f != "" {
			t := a.d.Templates[f]
			if _, ok, _ := sheetDraftWhy(sf, structuredName, f, &t); ok {
				family, familySource, familyReason = f, "ai", "The file's groups match this family."
			}
		}
	}
	if family == "" && !structuredSheet && !structuredOCR {
		// No family chosen, in the file or as a hint (#1159): guess one from
		// the name and the document, so the parts get groups and the plan has
		// something to move. It is marked "ai", never presented as the file's.
		family, familyReason = a.guessSourceFamily(r, name, facts)
		if family != "" {
			familySource = "ai"
		}
	}
	var tm *planner.Template
	if family != "" {
		t, known := a.d.Templates[family]
		if !known {
			a.fail(w, r, fmt.Errorf("%w: family %q has no template; known: %s", domain.ErrInvalid, family, a.families()))
			return
		}
		tm = &t
	}
	nameSource := ""
	if name == "" && sf != nil && strings.TrimSpace(sf.Product) != "" {
		name, nameSource = strings.TrimSpace(sf.Product), "file"
	}
	// A single spreadsheet whose rows read as a parts list is parsed by code,
	// as /v1/products/import did: each part keeps the group and each plant
	// the capabilities its own columns state (#1180), with no model call.
	// Anything else (PDFs, photos, sheets that do not parse) is read by AI.
	draft, fromSheet, why := sheetDraftWhy(sf, name, family, tm)
	if !fromSheet && sheetMissesCountry(sf) {
		a.fail(w, r, fmt.Errorf("%w: no country column", domain.ErrInvalid))
		return
	}
	if !fromSheet {
		a.d.Logger.InfoContext(r.Context(), "source extract: sheet read by AI", "request_id", requestRef(r.Context()), "why", why)
	}
	if !fromSheet {
		draft, fromSheet = ocrDraft(sf, name, family, tm)
	}
	if !fromSheet {
		var err error
		draft, err = a.d.Extractor.Extract(r.Context(), facts, name, tm)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if name == "" && draft.Product.Name != "" {
		nameSource = "ai"
	}
	draft.NameSource = nameSource
	if tm != nil {
		draft.Family, draft.FamilySource, draft.FamilyReason = family, familySource, familyReason
		if familySource == "ai" {
			draft.Warnings = append(draft.Warnings, fmt.Sprintf("UndeLabs guessed the product family: %s. Each part's group comes from this guess. Check them, and pick another family if it is wrong.", tm.Name))
		}
	}
	sf.Apply(&draft)
	draft.SourceFacts, draft.SourceFactsCut = sf.FactsBlock(facts)
	if len(draft.SourceFactsCut) > 0 {
		draft.Warnings = append(draft.Warnings, "Only part of the document's facts will go into the check: "+strings.Join(draft.SourceFactsCut, "; ")+".")
	}
	if metadata, ok := in["source_unreadable"]; ok {
		raw, _ := json.Marshal(metadata)
		var missing []extract.Unreadable
		if json.Unmarshal(raw, &missing) == nil {
			draft.Unreadable = append(draft.Unreadable, missing...)
		}
	}
	writeJSON(w, 200, draft)
}
func (a *api) sourceBody(r *http.Request, body any, ctx context.Context, p confidential.Principal) (any, *workflow.UploadRef, []string, error) {
	m, ok := body.(map[string]any)
	if !ok {
		return body, nil, nil, nil
	}
	// The document's facts and their status are decided here from the stored
	// source; whatever a client sends under these names is discarded.
	stripReservedSourceKeys(m)
	sourceID, _ := m["source_id"].(string)
	if sourceID == "" {
		sourceID = r.PathValue("source")
	}
	if sourceID == "" {
		return body, nil, nil, nil
	}
	actual := a.principalOf(r)
	if !actual.Verified() && actual.Owner == "" {
		return nil, nil, nil, confidential.ErrDenied
	}
	ref, sealed, err := a.d.PrivacyAuthority.ResolveUpload(ctx, p, sourceID)
	if errors.Is(err, confidential.ErrDenied) || errors.Is(err, confidential.ErrStale) {
		return nil, nil, nil, fmt.Errorf("%w: %w", errSourceGone, err)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	sourcePrincipal := p
	sourcePrincipal.Tenant = ref.Scope.Tenant
	sourceContext := a.d.PrivacyAuthority.WithAccess(ctx, sourcePrincipal, a.privacyAccess(r, actual))
	raw, err := a.d.Privacy.Service().OpenArtifact(sourceContext, sourcePrincipal, ref.Scope, confidential.PurposeCustomerWorkflow, "source", sealed)
	if err != nil {
		return nil, nil, nil, err
	}
	var stored map[string]any
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return nil, nil, nil, confidential.ErrStale
	}
	out := map[string]any{}
	// A supplied product or narrative is a replacement, not a request to revive
	// omitted narrative/holding/cost inputs. Explicit request values still win below.
	replacement := m["product"] != nil || m["facts"] != nil
	for _, k := range []string{"facts", "product", "family", "name", "date", "current_origin", "jurisdiction", "japan", "economics"} {
		if replacement && (k == "facts" || k == "current_origin" || k == "economics") {
			continue
		}
		if v, yes := stored[k]; yes {
			out[k] = v
		}
	}
	for k, v := range m {
		if k != "source_id" {
			out[k] = v
		}
	}
	if strings.HasSuffix(r.URL.Path, "/extract") {
		if missing, ok := stored["unreadable"]; ok {
			out["source_unreadable"] = missing
		}
		for _, k := range []string{"sheet_facts", "family_hint"} {
			if v, ok := stored[k]; ok {
				if sf, isMap := v.(map[string]any); isMap && k == "sheet_facts" && m["facts"] != nil {
					// The caller's own facts replace the document's text; the
					// stored tables would regenerate it, so they are not carried.
					cp := make(map[string]any, len(sf))
					for name, field := range sf {
						if name != "tables" {
							cp[name] = field
						}
					}
					v = cp
				}
				out[k] = v
			}
		}
	}
	if r.URL.Path == "/v1/cases/predict" {
		delete(out, "name")
		if block, _ := stored["source_facts"].(string); block != "" {
			out["source_facts"], out["source_facts_status"] = block, "included"
			if cut, _ := stored["source_facts_cut"].([]any); len(cut) > 0 {
				out["source_facts_status"] = "included_partial"
			}
			switch {
			case m["facts"] != nil && !generatedFacts(stored["product"], m):
				// the caller's own facts replace the narrative
				delete(out, "source_facts")
				out["source_facts_status"] = "omitted_facts_replaced"
			case m["product"] != nil && !sameProduct(stored["product"], m["product"]):
				delete(out, "source_facts")
				out["source_facts_status"] = "omitted_product_edited"
			}
		}
	}
	var sealedTyped []string
	for _, k := range []string{"facts", "source_facts"} {
		if s, ok := out[k].(string); ok && s != "" && m[k] == nil {
			sealedTyped = append(sealedTyped, s)
		}
	}
	return out, &ref, sealedTyped, nil
}
func (a *api) addDraftReference(r *http.Request, b *privacyBuffer) error {
	if b.status >= 400 {
		return nil
	}
	p := r.URL.Path
	if p != "/v1/products/extract" && p != "/v1/products/extract-media" && p != "/v1/products/import" && !strings.HasSuffix(p, "/extract") && !(r.Method == "GET" && (strings.HasPrefix(p, "/v1/cases/") || strings.HasPrefix(p, "/v1/demos/")) && r.PathValue("id") != "") {
		return nil
	}
	principal := a.principalOf(r)
	if !principal.mayCreateCases() {
		return nil
	}
	if !principal.Verified() && principal.Owner == "" {
		return nil
	}
	var draft map[string]any
	if json.Unmarshal(b.body.Bytes(), &draft) != nil {
		return confidential.ErrAmbiguousEntity
	}
	var payload any = draft
	if prediction, ok := draft["predict"].(map[string]any); ok {
		payload = prediction
	}
	if state := privacyStateOf(r.Context()); state != nil && state.snapshot != nil && r.Method == "GET" {
		snapshot := state.snapshot
		payload = map[string]any{"facts": a.withSupplierFacts(*snapshot, snapshot.Facts), "product": snapshot.Product, "family": snapshot.Family, "date": snapshot.Date, "economics": snapshot.Economics, "jurisdiction": jurisdiction.Of(snapshot.Jurisdiction).Code, "japan": snapshot.Japan}
	}
	ref, err := a.savePrivacySource(r, payload)
	if err != nil {
		return err
	}
	for k, v := range ref {
		draft[k] = v
	}
	raw, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	b.body = *bytes.NewBuffer(raw)
	return nil
}

// generatedFacts reports whether the request's facts are exactly what the page
// writes from the request's own product when no family applies, and that
// product's description is the draft's: then the request holds no narrative of
// its own, and the sealed document block may follow (the product check still
// runs). Anything else, even a changed line, is the caller's own narrative. A
// client flag is never read; this is decided from the text and the stored draft.
func generatedFacts(stored any, m map[string]any) bool {
	facts, ok := m["facts"].(string)
	if !ok || m["product"] == nil || m["family"] != nil && m["family"] != "" {
		return false
	}
	was, now := asProduct(stored), asProduct(m["product"])
	if was == nil || now == nil || strings.TrimSpace(was.Description) != strings.TrimSpace(now.Description) {
		return false
	}
	return facts == extract.StructuredFacts(*now)
}

// sameProduct reports whether a request's product reads the same, for a
// prediction, as the draft the source stored (extract.ProductFingerprint).
// Anything that does not decode as a product is a difference.
func sameProduct(stored, request any) bool {
	a, b := asProduct(stored), asProduct(request)
	return a != nil && b != nil && extract.ProductFingerprint(*a) == extract.ProductFingerprint(*b)
}

func asProduct(v any) *domain.Product {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var p domain.Product
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}
	return &p
}

// sourceFamilyText is how much of a document the family guess reads.
const sourceFamilyText = 1800

// guessSourceFamily asks the family check which template a source belongs
// to, from its product name and the start of its text (#1159). Only a sure
// match (>= 0.6, as for a sheet import) is returned; no checker, no text, a
// failed check or "none" leave the family empty.
func (a *api) guessSourceFamily(r *http.Request, name, facts string) (family, reason string) {
	if a.d.Family == nil {
		return "", ""
	}
	doc := strings.TrimSpace(facts)
	if rs := []rune(doc); len(rs) > sourceFamilyText {
		doc = string(rs[:sourceFamilyText])
	}
	if doc == "" && name == "" {
		return "", ""
	}
	text := "Document: " + doc
	if name != "" {
		text = "Product name: " + name + "\n" + text
	}
	if a.d.Privacy != nil {
		clean, err := a.privacyPrepared(r.Context(), text)
		if err != nil {
			return "", ""
		}
		text = clean.(string)
	}
	res, err := a.d.Family.Check(r.Context(), text)
	if err != nil {
		a.d.Logger.WarnContext(r.Context(), "source extract: family check failed; parts left without groups", "request_id", requestRef(r.Context()), "err", logsafe.Err(err))
		return "", ""
	}
	if res.Family == familycheck.None || res.Confidence < 0.6 {
		return "", ""
	}
	if _, known := a.d.Templates[res.Family]; !known {
		return "", ""
	}
	return res.Family, res.Reason
}

// sheetDraft builds a draft from the stored rows of an uploaded spreadsheet,
// when every table is a sheet and bom.Parse reads at least one part from one
// of them (#1180). The rows are the stored, privacy-projected cells, as
// the AI reader would see them; the response is restored the same way.
func sheetDraft(sf *extract.SheetFacts, name, family string, tm *planner.Template) (extract.Draft, bool) {
	d, ok, _ := sheetDraftWhy(sf, name, family, tm)
	return d, ok
}

// sheetDraftWhy is sheetDraft with a fixed, value-free reason when no sheet
// was read by code, for the log.
func sheetDraftWhy(sf *extract.SheetFacts, name, family string, tm *planner.Template) (extract.Draft, bool, string) {
	if sf == nil || len(sf.Tables) == 0 {
		return extract.Draft{}, false, "no_tables"
	}
	for _, t := range sf.Tables {
		if t.Source != extract.TableSheet {
			return extract.Draft{}, false, "not_a_sheet"
		}
	}
	// Read the first structured parts sheet without inventing missing groups.
	why := ""
	for i, t := range sf.Tables {
		var rows [][]string
		for _, rf := range t.Rows {
			if rf.Kind == "" && len(rf.Cells) > 0 {
				rows = append(rows, rf.Cells)
			}
		}
		rows = unmaskGroupCells(rows, tm)
		if sheetRowsHook != nil {
			sheetRowsHook(rows)
		}
		n := name
		if n == "" {
			n = "Parts list"
		}
		p, warnings, err := bom.Parse(rows, bom.Options{Name: n, Family: family, Template: tm})
		switch {
		case len(rows) == 0:
			why += fmt.Sprintf("+s%d:no_rows:%d", i+1, len(t.Rows))
			continue
		case err != nil:
			why += fmt.Sprintf("+s%d:%s:%d", i+1, parseErrKind(err), len(rows))
			continue
		}
		assemblyAsOperation(&p, tm)
		statedGroups := false
		for _, h := range rows[0] {
			if strings.Contains(strings.ToLower(h), "group") {
				statedGroups = true
			}
		}
		if tm != nil || len(rows[0]) > 2 && !statedGroups {
			grouped := true
			for _, c := range p.Components {
				if c.Group == "" {
					grouped = false
				}
			}
			if !grouped {
				why += fmt.Sprintf("+s%d:no_group:%d", i+1, len(rows))
				continue
			}
		}
		if warnings == nil {
			warnings = []string{}
		}
		if name == "" {
			p.Name = ""
		}
		// Costs at other plants (#1328), keyed by this product's plant IDs.
		// ParseMoney's warnings are already in the sheet facts.
		m, _ := bom.ParseMoney(rows, bom.Options{Name: n, Family: family, Template: tm})
		return extract.Draft{Source: "sheet", Product: p, Plants: []extract.Plant{}, Components: []extract.Row{}, Operations: []extract.Row{}, Warnings: warnings, Questions: []extract.Question{}, OtherPlantCosts: m.OtherPlant}, true, ""
	}
	return extract.Draft{}, false, strings.TrimPrefix(why, "+")
}

// assemblyRow is a parts-list row that says where the product is put
// together ("Final assembly", "Assembled in"), not a part (#1282). A
// subassembly such as "Motor-fan assembly" is a part and does not match.
var assemblyRow = regexp.MustCompile(`(?i)^\s*(final\s+assembly|assembly|assembled(\s+in)?|assembly\s+(plant|site|location|country))(\s*(and|&|/|,)\s*[a-z][a-z ]*)?\s*$`)

// assemblyAsOperation turns the assembly rows of a sheet that states no
// steps of its own into the product's final assembly at that country's
// plant, as the AI reader did, so the assembly country is filled in.
func assemblyAsOperation(p *domain.Product, tm *planner.Template) {
	if len(p.Operations) > 0 || len(p.Components) < 2 {
		return
	}
	group := ""
	if tm != nil {
		if _, ok := tm.Group("final_assembly"); ok {
			group = "final_assembly"
		}
	}
	var keep []domain.Component
	var ops []domain.Operation
	for _, c := range p.Components {
		plant := c.Plant
		if plant == "" {
			for _, pl := range p.Plants {
				if pl.Country != "" && strings.EqualFold(pl.Country, c.MadeIn) {
					plant = pl.ID
				}
			}
		}
		if !assemblyRow.MatchString(c.Name) || plant == "" || (c.Group != "" && c.Group != "final_assembly") {
			keep = append(keep, c)
			continue
		}
		ops = append(ops, domain.Operation{Name: strings.TrimSpace(c.Name), Plant: plant, Group: group})
	}
	if len(ops) == 0 || len(keep) == 0 {
		return
	}
	p.Components, p.Operations = keep, ops
}

// sheetMissesCountry reports a parts sheet whose header has no column that
// could say where a part is made (#1262): nothing, model or not, can fill
// the countries in, so the request is refused at once with a fixed reason.
func sheetMissesCountry(sf *extract.SheetFacts) bool {
	if sf == nil || len(sf.Tables) == 0 {
		return false
	}
	for _, t := range sf.Tables {
		if t.Source != extract.TableSheet {
			return false
		}
		var rows [][]string
		for _, rf := range t.Rows {
			if rf.Kind == "" && len(rf.Cells) > 0 {
				rows = append(rows, rf.Cells)
			}
		}
		// Only a plain table: a full header row of a few columns, then rows
		// of the same width. Titles, notes or merged cells go to the reader.
		if len(rows) < 2 || len(rows[0]) < 2 || len(rows[0]) > 4 {
			return false
		}
		for _, row := range rows {
			if len(row) != len(rows[0]) {
				return false
			}
		}
		for _, h := range rows[0] {
			if strings.TrimSpace(h) == "" || countryHeader.MatchString(h) {
				return false
			}
		}
		for _, row := range rows[1:] {
			for _, v := range row {
				if _, ok := domain.KnownCountry(strings.TrimSpace(v)); ok {
					return false
				}
			}
		}
	}
	return true
}

var countryHeader = regexp.MustCompile(`(?i)countr|origin|made|from|where|source|supplier|locat|plant|site|factory|descri|detail|note|text|comment|\[`)

// maskToken is one privacy token, such as [PERSON_l7s7iflf3pwk].
var maskToken = regexp.MustCompile(`\[[A-Z]+(?:_[A-Z]+)*_[a-z0-9]+\]`)

// unmaskGroupCells restores group ids in the Group and capabilities columns
// that the privacy layer masked in part (#1180): a part named "fan" is
// private, so motor_fan_assembly arrives as motor_[PERSON_x]_assembly. Group
// ids are a public, closed list, so a masked id that fits exactly one of the
// template's ids is that id. Other cells are left as they are.
// familyFromSheetGroups names the one template whose group ids hold every
// group a structured sheet states, with no model call.
func (a *api) familyFromSheetGroups(sf *extract.SheetFacts) string {
	if sf == nil {
		return ""
	}
	match := ""
	for id, t := range a.d.Templates {
		ids := map[string]bool{}
		for _, g := range t.Groups {
			ids[g.ID] = true
		}
		seen, fits := 0, true
		for _, tb := range sf.Tables {
			var rows [][]string
			for _, rf := range tb.Rows {
				if rf.Kind == "" && len(rf.Cells) > 0 {
					rows = append(rows, rf.Cells)
				}
			}
			rows = unmaskGroupCells(rows, &t)
			if len(rows) < 2 {
				continue
			}
			col := -1
			for i, h := range rows[0] {
				if strings.Contains(strings.ToLower(h), "group") {
					col = i
					break
				}
			}
			if col < 0 {
				continue
			}
			for _, r := range rows[1:] {
				if col >= len(r) {
					continue
				}
				for _, g := range strings.Split(r[col], ";") {
					g = strings.ToLower(strings.TrimSpace(g))
					if g == "" || g == "final_assembly" || g == "bought_in" {
						continue
					}
					seen++
					if !ids[g] {
						fits = false
					}
				}
			}
		}
		if seen == 0 {
			return ""
		}
		if !fits {
			continue
		}
		if match != "" {
			return ""
		}
		match = id
	}
	return match
}

func unmaskGroupCells(rows [][]string, tm *planner.Template) [][]string {
	if tm == nil || len(rows) == 0 {
		return rows
	}
	var cols []int
	for i, h := range rows[0] {
		h = strings.ToLower(h)
		if strings.Contains(h, "group") || strings.Contains(h, "capabilit") {
			cols = append(cols, i)
		}
	}
	if len(cols) == 0 {
		return rows
	}
	fix := func(piece string) string {
		v := strings.TrimSpace(piece)
		if !maskToken.MatchString(v) || !strings.Contains(maskToken.ReplaceAllString(v, ""), "_") {
			return piece
		}
		var pat strings.Builder
		pat.WriteString("^")
		last := 0
		for _, m := range maskToken.FindAllStringIndex(v, -1) {
			pat.WriteString(regexp.QuoteMeta(v[last:m[0]]))
			pat.WriteString("[a-z0-9]+(?:_[a-z0-9]+)*")
			last = m[1]
		}
		pat.WriteString(regexp.QuoteMeta(v[last:]))
		pat.WriteString("$")
		re, err := regexp.Compile(pat.String())
		if err != nil {
			return piece
		}
		found := ""
		for _, g := range tm.Groups {
			if re.MatchString(g.ID) {
				if found != "" {
					return piece // two ids fit: leave it
				}
				found = g.ID
			}
		}
		if found == "" {
			return piece
		}
		return strings.Replace(piece, v, found, 1)
	}
	out := make([][]string, len(rows))
	out[0] = rows[0]
	for r, row := range rows[1:] {
		nr := append([]string(nil), row...)
		for _, c := range cols {
			if c >= len(nr) || !strings.Contains(nr[c], "[") {
				continue
			}
			parts := strings.Split(nr[c], ";")
			for i := range parts {
				parts[i] = fix(parts[i])
			}
			nr[c] = strings.Join(parts, ";")
		}
		out[r+1] = nr
	}
	return out
}

// sheetRowsHook sees the rows the code reader gets; tests only, nil in use.
var sheetRowsHook func(rows [][]string)

// parseErrKind names a bom.Parse error without any cell value.
func parseErrKind(err error) string {
	m := err.Error()
	switch {
	case strings.Contains(m, "product name is required"):
		return "no_name"
	case strings.Contains(m, "made_in is required"):
		return "made_in"
	case strings.Contains(m, "hts"):
		return "hts"
	case strings.Contains(m, "header row needs"):
		return "header"
	case strings.Contains(m, "name and country are required"):
		return "name_or_country"
	case strings.Contains(m, "plant"):
		return "plant"
	case strings.Contains(m, "rows; the limit"):
		return "too_many_rows"
	case strings.Contains(m, "needs a header row"):
		return "no_parts"
	}
	return "other"
}

var spacedCode = regexp.MustCompile(`^[A-Za-z0-9]+(-\s*[A-Za-z0-9]+)+$`)

// ocrDraft builds a draft from the OCR tables of a scanned parts list, one
// record per table row, when bom.Parse reads at least one part from them
// (#1199). A cell OCR could not read is left empty and named in a warning; a
// printed line that is not a row is counted in a warning, never made a part.
func ocrDraft(sf *extract.SheetFacts, name, family string, tm *planner.Template) (extract.Draft, bool) {
	if sf == nil || len(sf.Tables) == 0 {
		return extract.Draft{}, false
	}
	for _, t := range sf.Tables {
		if t.Source != extract.TableOCR {
			return extract.Draft{}, false
		}
	}
	set := extract.ReadOCRRecords(withCarriedHeaders(sf.Tables))
	if len(set.Records) < 2 {
		return extract.Draft{}, false
	}
	head := set.Records[0]
	col := func(words ...string) int {
		for j, h := range head {
			h = strings.ToLower(h)
			for _, w := range words {
				if strings.Contains(h, w) {
					return j
				}
			}
		}
		return -1
	}
	typ, nameCol, qty, part := col("type"), col("name", "description"), col("qty", "quantity"), col("part")
	unclear := map[string]bool{}
	var columns []string
	guessed := 0
	rows := [][]string{head}
	for _, rec := range set.Records[1:] {
		row := make([]string, len(rec))
		for j, c := range rec {
			c = strings.TrimSpace(c)
			if spacedCode.MatchString(c) {
				c = strings.Join(strings.Fields(c), "")
			}
			if strings.Contains(c, "[unclear]") {
				label := "column " + strconv.Itoa(j+1)
				if j < len(head) && strings.TrimSpace(head[j]) != "" {
					label = strings.TrimSpace(head[j])
				}
				if !unclear[label] {
					unclear[label] = true
					columns = append(columns, label)
				}
				if j == nameCol {
					// A name keeps the words OCR read; the rest is named in the warning.
					c = strings.Join(strings.Fields(strings.ReplaceAll(c, "[unclear]", "")), " ")
				} else {
					c = ""
				}
			}
			row[j] = c
		}
		if nameCol >= 0 && nameCol < len(row) && row[nameCol] == "" && part >= 0 && part < len(row) {
			row[nameCol] = row[part]
		}
		if typ >= 0 && typ < len(row) && row[typ] == "" && qty >= 0 && qty < len(row) {
			// A row whose type OCR could not read is a step when it has no
			// quantity, as every step of a parts list does, and a part otherwise.
			row[typ] = "component"
			if row[qty] == "" {
				row[typ] = "operation"
			}
			guessed++
		}
		rows = append(rows, row)
	}
	n := name
	if n == "" {
		n = "Parts list"
	}
	p, warnings, err := bom.Parse(unmaskGroupCells(rows, tm), bom.Options{Name: n, Family: family, Template: tm})
	if name == "" {
		p.Name = ""
	}
	if err != nil || len(p.Components) == 0 {
		return extract.Draft{}, false
	}
	if warnings == nil {
		warnings = []string{}
	}
	if len(columns) > 0 {
		warnings = append(warnings, "Some cells of the scan could not be read and are left empty ("+strings.Join(columns, ", ")+"). Fill them in from the document.")
	}
	if guessed > 0 {
		warnings = append(warnings, fmt.Sprintf("The type of %d rows could not be read: rows with a quantity are parts, rows without one are steps. Check them.", guessed))
	}
	skipped := 0
	for _, r := range set.Rejected {
		if r.Reason != extract.RejectRepeatedHeader {
			skipped++
		}
	}
	if skipped > 0 {
		warnings = append(warnings, fmt.Sprintf("%d printed lines of the table were not read as rows. Check the parts against the document.", skipped))
	}
	return extract.Draft{Source: "ocr", Product: p, Plants: []extract.Plant{}, Components: []extract.Row{}, Operations: []extract.Row{}, Warnings: warnings, Questions: []extract.Question{}}, true
}

// withCarriedHeaders gives each later page's carried header the cells of the
// first page's header. Privacy projection never renders carried cells, and
// without them a page that continues the table reads as a new table.
func withCarriedHeaders(ts []extract.TableFact) []extract.TableFact {
	var head []string
	out := make([]extract.TableFact, len(ts))
	for i, t := range ts {
		out[i] = t
		for j, r := range t.Rows {
			if r.Kind == extract.RowData && len(r.Cells) > 0 && head == nil {
				head = r.Cells
			}
			if r.Kind == extract.RowCarry && len(r.Cells) == 0 && head != nil {
				rows := append([]extract.RowFact(nil), t.Rows...)
				rows[j].Cells = append([]string(nil), head...)
				out[i].Rows = rows
			}
		}
	}
	return out
}
