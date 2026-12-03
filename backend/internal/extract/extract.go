// Package extract drafts a structured product from pasted facts text, so the
// "Paste a description" path can still feed the plan search. The model reads
// the numbered paragraphs and lists components, operations and countries;
// code then builds plants, checks groups against the family template, cites
// paragraphs, and lists what the text cannot answer. The user edits the draft
// before anything is saved.
package extract

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
)

// PromptVersion is recorded with every draft.
const PromptVersion = "extract-v3"

const system = `You turn a product description from a U.S. Customs ruling request into a parts list. The paragraphs are numbered [1], [2], ...

List:
- product: the product name.
- components: every part the text names, one per entry. If the text lists several parts together ("the PCBA, motor, fan ... are sourced from China"), make one entry per part. country is the country the text STATES for that part; if the text mentions a part without saying where it is made (for example a screw named only in an assembly step), give country "" — never infer it from other parts. paragraph is where the part is first named with its country (or first named, if no country).
- operations: the assembly or processing the text describes as something done (fitting, soldering, fastening, testing...), one entry per sentence that describes it, keeping that sentence's steps together in the name; with the country where it happens and its paragraph. A statement of where parts are produced or sourced is not an operation.
- plants: a plant or supplier the text names, with its country. Usually the text names none: return an empty list then.
- stated_component_count: the number of components the text states in total (e.g. "24 components"), or null.
- notes: anything the text leaves unclear about where a part is made.

For "group", use one of the operation groups given (the id), or "" if none fits. Use only what the text says; never invent parts, countries or plants.`

// Row is a drafted component or operation with where it came from. A row
// drafted from text cites SourceParagraph; a row read from media cites
// SourceFile and SourcePage (1-based) and has SourceParagraph 0. Unclear is
// true when the model said it was not sure it read the row correctly.
type Row struct {
	Name            string `json:"name"`
	MadeIn          string `json:"made_in"`
	Plant           string `json:"plant"`
	Group           string `json:"group"`
	SourceParagraph int    `json:"source_paragraph"`
	SourceFile      int    `json:"source_file,omitempty"`
	SourcePage      int    `json:"source_page,omitempty"`
	Unclear         bool   `json:"unclear,omitempty"`
	GroupGuessed    bool   `json:"group_guessed"`
}

// Plant is a drafted plant; NameGuessed is true when the text named no plant
// and the name is "<Country> plant".
type Plant struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Country      string   `json:"country"`
	Capabilities []string `json:"capabilities"`
	NameGuessed  bool     `json:"name_guessed"`
}

// Question is something the plan search needs that the text cannot answer.
type Question struct {
	PlantID string   `json:"plant_id"`
	Ask     string   `json:"ask"`
	Options []string `json:"options"`
}

// Draft is the editable result.
type Draft struct {
	// OtherPlantCosts are a parsed sheet's per-part costs at other plants
	// (#1328), joined into the group costs by SheetFacts.Apply. Never sent.
	OtherPlantCosts []bom.OtherPlantCost `json:"-"`
	Product         domain.Product       `json:"product"`
	Plants          []Plant              `json:"plants"`
	Components      []Row                `json:"components"`
	Operations      []Row                `json:"operations"`
	Warnings        []string             `json:"warnings"`
	Questions       []Question           `json:"questions"`
	Paragraphs      int                  `json:"paragraphs"`
	Trace           domain.Trace         `json:"trace"`
	// Set only by ExtractMedia.
	Source     string       `json:"source,omitempty"` // "media", or "sheet" for a spreadsheet parsed by code
	Files      []media.Info `json:"files,omitempty"`
	Unreadable []Unreadable `json:"unreadable,omitempty"`
	// Simulated is true when the draft came from the local fake model: it
	// did not read the files and the rows are a fixed example.
	Simulated bool `json:"simulated,omitempty"`
	// Set by a source draft: where the name and family came from, the money
	// and tariff code the file states, and the part facts it states.
	Family           string             `json:"family,omitempty"`
	FamilySource     string             `json:"family_source,omitempty"` // given | file | default | ai
	FamilyReason     string             `json:"family_reason,omitempty"` // why the family check chose it (ai only)
	NameSource       string             `json:"name_source,omitempty"`   // file | ai (absent: the user's own)
	Economics        *planner.Economics `json:"economics,omitempty"`
	EconomicsSources map[string]string  `json:"economics_sources,omitempty"`
	SheetFacts       *SheetFacts        `json:"sheet_facts,omitempty"`
	// SourceFacts is the document's own facts for the prediction (FactsBlock).
	// It is stored with the draft; the server, never a client, decides whether
	// a prediction may carry it.
	SourceFacts string `json:"source_facts,omitempty"`
	// SourceFactsCut says what did not fit in SourceFacts; empty is complete.
	SourceFactsCut []string `json:"source_facts_cut,omitempty"`
}

// Unreadable is a place in the media the model could not read.
type Unreadable struct {
	File int    `json:"file"`
	Page int    `json:"page"`
	What string `json:"what"`
}

// answerRow is one component or operation as the model lists it. Text
// answers cite Paragraph; media answers cite File and Page and say Legible.
type answerRow struct {
	Name      string `json:"name"`
	Country   string `json:"country"`
	Group     string `json:"group"`
	Paragraph int    `json:"paragraph"`
	File      int    `json:"file"`
	Page      int    `json:"page"`
	Legible   *bool  `json:"legible"`
}

type answer struct {
	Product    string      `json:"product"`
	Components []answerRow `json:"components"`
	Operations []answerRow `json:"operations"`
	Plants     []struct {
		Name    string `json:"name"`
		Country string `json:"country"`
	} `json:"plants"`
	StatedCount *int         `json:"stated_component_count"`
	Notes       []string     `json:"notes"`
	Unreadable  []Unreadable `json:"unreadable"`
}

var rowSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"name": map[string]any{"type": "string"}, "country": map[string]any{"type": "string"},
		"group": map[string]any{"type": "string"}, "paragraph": map[string]any{"type": "integer"},
	},
	"required": []string{"name", "country", "group", "paragraph"},
}

var schema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"product":    map[string]any{"type": "string"},
		"components": map[string]any{"type": "array", "items": rowSchema},
		"operations": map[string]any{"type": "array", "items": rowSchema},
		"plants": map[string]any{"type": "array", "items": map[string]any{"type": "object",
			"properties": map[string]any{"name": map[string]any{"type": "string"}, "country": map[string]any{"type": "string"}},
			"required":   []string{"name", "country"}}},
		"stated_component_count": map[string]any{"type": []string{"integer", "null"}},
		"notes":                  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required": []string{"product", "components", "operations", "plants", "stated_component_count", "notes"},
}

// Extractor drafts products.
type Extractor struct {
	model llm.Model
	id    string
	prep  Preparer
}

// New returns an extractor using modelID.
func New(m llm.Model, modelID string) *Extractor { return &Extractor{model: m, id: modelID} }

// Paragraphs splits facts on blank lines, as CBP restatements are written.
func Paragraphs(facts string) []string {
	var out []string
	for _, p := range regexp.MustCompile(`\n\s*\n`).Split(facts, -1) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Extract drafts a product from facts. tm may be nil (no family): rows then
// have no groups and there are no capability questions.
func (x *Extractor) Extract(ctx context.Context, facts, name string, tm *planner.Template) (Draft, error) {
	paras := Paragraphs(facts)
	if len(paras) == 0 {
		return Draft{}, fmt.Errorf("extract: %w: facts are required", domain.ErrInvalid)
	}
	var b strings.Builder
	if tm != nil {
		b.WriteString("OPERATION GROUPS:\n")
		for _, g := range tm.Groups {
			fmt.Fprintf(&b, "- %s: %s (%s)\n", g.ID, g.Name, strings.Join(g.Operations, "; "))
		}
		b.WriteString("\n")
	}
	b.WriteString("TEXT:\n")
	for i, p := range paras {
		fmt.Fprintf(&b, "[%d] %s\n\n", i+1, truncateAtLine(p, 4000))
	}
	resp, err := x.model.Generate(ctx, llm.Request{Model: x.id, System: system,
		Messages:   []llm.Message{{Role: llm.RoleUser, Content: b.String()}},
		JSONSchema: schema, SchemaName: "product_draft", MaxOutputTokens: 6000})
	if err != nil {
		return Draft{}, fmt.Errorf("extract: %w", err)
	}
	var a answer
	if err := resp.DecodeJSON(&a); err != nil {
		return Draft{}, fmt.Errorf("extract: %w", err)
	}
	d := build(a, cites{paragraphs: len(paras)}, name, tm)
	d.Trace = domain.Trace{Provider: resp.Provider, ModelID: resp.ModelID, PromptVersion: PromptVersion,
		InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens, LatencyMS: resp.Latency.Milliseconds()}
	return d, nil
}

var nonID = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string { return strings.Trim(nonID.ReplaceAllString(strings.ToLower(s), "_"), "_") }

// cites says what the model's citations point into: paragraphs of text, or
// files (with pages) of media.
type cites struct {
	paragraphs int
	pages      []int // media: pages per file (1 for an image); nil for text
}

func (c cites) media() bool { return c.pages != nil }

// build turns the model's answer into a checked draft. Pure, for testing.
func build(a answer, src cites, name string, tm *planner.Template) Draft {
	d := Draft{Plants: []Plant{}, Components: []Row{}, Operations: []Row{}, Warnings: []string{}, Questions: []Question{}, Paragraphs: src.paragraphs}
	noun := "text"
	if src.media() {
		noun = "document"
	}
	plantFor := map[string]string{} // country -> plant id
	addPlant := func(pname, country string, guessed bool) string {
		if id, ok := plantFor[country]; ok && guessed {
			return id
		}
		id := slug(pname)
		for _, p := range d.Plants {
			if p.ID == id {
				return id
			}
		}
		d.Plants = append(d.Plants, Plant{ID: id, Name: pname, Country: country, Capabilities: []string{}, NameGuessed: guessed})
		if _, ok := plantFor[country]; !ok {
			plantFor[country] = id
		}
		return id
	}
	for _, p := range a.Plants {
		if c := domain.NormalizeCountry(p.Country); c != "" && strings.TrimSpace(p.Name) != "" {
			addPlant(strings.TrimSpace(p.Name), c, false)
		}
	}
	checkGroup := func(g string) (string, bool) {
		if tm == nil {
			return "", false
		}
		g = strings.TrimSpace(g)
		if _, ok := tm.Group(g); ok {
			return g, false
		}
		return "", g != ""
	}
	// cite fills where a row came from, warning about a citation that points
	// at nothing.
	cite := func(r *Row, a answerRow) {
		if !src.media() {
			if a.Paragraph < 1 || a.Paragraph > src.paragraphs {
				d.Warnings = append(d.Warnings, fmt.Sprintf("%q: the paragraph cited (%d) is not in the text", r.Name, a.Paragraph))
				return
			}
			r.SourceParagraph = a.Paragraph
			return
		}
		r.Unclear = a.Legible != nil && !*a.Legible
		if a.File < 1 || a.File > len(src.pages) {
			d.Warnings = append(d.Warnings, fmt.Sprintf("%q: the file cited (%d) was not sent", r.Name, a.File))
			return
		}
		r.SourceFile = a.File
		if a.Page >= 1 && a.Page <= src.pages[a.File-1] {
			r.SourcePage = a.Page
		}
	}
	seen := map[string]bool{}
	var noCountry, shortened []string
	short := func(n string) string {
		if s, cut := shortName(n); cut {
			shortened = append(shortened, s)
			return s
		}
		return n
	}
	for _, c := range a.Components {
		n, country := short(strings.TrimSpace(c.Name)), domain.NormalizeCountry(c.Country)
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		if country == "" {
			noCountry = append(noCountry, n)
			continue
		}
		g, bad := checkGroup(c.Group)
		row := Row{Name: n, MadeIn: country, Plant: addPlant(country+" plant", country, true), Group: g,
			GroupGuessed: tm != nil && (g == "" || bad)}
		cite(&row, c)
		d.Components = append(d.Components, row)
	}
	for _, o := range a.Operations {
		n, country := short(strings.TrimSpace(o.Name)), domain.NormalizeCountry(o.Country)
		if n == "" || country == "" {
			continue
		}
		g, bad := checkGroup(o.Group)
		row := Row{Name: n, MadeIn: country, Plant: addPlant(country+" plant", country, true), Group: g,
			GroupGuessed: tm != nil && (g == "" || bad)}
		cite(&row, o)
		d.Operations = append(d.Operations, row)
	}
	for _, n := range shortened {
		d.Warnings = append(d.Warnings, fmt.Sprintf("A name longer than %d characters was shortened to %q; edit it if the cut lost something.", MaxNameRunes, n))
	}
	if len(noCountry) > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("The "+noun+" mentions %s without saying where %s made; add %s if %s count.",
			strings.Join(noCountry, ", "), map[bool]string{true: "it is", false: "they are"}[len(noCountry) == 1],
			map[bool]string{true: "it", false: "them"}[len(noCountry) == 1], map[bool]string{true: "it should", false: "they should"}[len(noCountry) == 1]))
	}
	// Capabilities: what each plant does now; the plan search needs more.
	does := map[string]map[string]bool{}
	for _, r := range append(append([]Row{}, d.Components...), d.Operations...) {
		if r.Group == "" {
			continue
		}
		if does[r.Plant] == nil {
			does[r.Plant] = map[string]bool{}
		}
		does[r.Plant][r.Group] = true
	}
	for i := range d.Plants {
		for g := range does[d.Plants[i].ID] {
			d.Plants[i].Capabilities = append(d.Plants[i].Capabilities, g)
		}
		sort.Strings(d.Plants[i].Capabilities)
		if tm == nil {
			continue
		}
		var opts []string
		for _, g := range tm.Groups {
			if g.Movable && !does[d.Plants[i].ID][g.ID] {
				opts = append(opts, g.ID)
			}
		}
		if len(opts) > 0 {
			d.Questions = append(d.Questions, Question{PlantID: d.Plants[i].ID,
				Ask: fmt.Sprintf("What else could the %s make?", d.Plants[i].Name), Options: opts})
		}
	}
	if a.StatedCount != nil && *a.StatedCount > len(d.Components) {
		d.Warnings = append(d.Warnings, fmt.Sprintf("The %s says %d components; it names %d.", noun, *a.StatedCount, len(d.Components)))
	}
	ungrouped := 0
	for _, r := range d.Components {
		if r.Group == "" {
			ungrouped++
		}
	}
	if tm != nil && ungrouped > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%d component(s) have no operation group; the plan search cannot move them until you pick one.", ungrouped))
	}
	if src.media() {
		var unclear []string
		for _, r := range append(append([]Row{}, d.Components...), d.Operations...) {
			if r.Unclear {
				unclear = append(unclear, r.Name)
			}
		}
		if len(unclear) > 0 {
			d.Warnings = append(d.Warnings, fmt.Sprintf("Hard to read, check against the document: %s.", strings.Join(unclear, ", ")))
		}
		for _, u := range a.Unreadable {
			what := strings.TrimSpace(u.What)
			if what == "" || u.File < 1 || u.File > len(src.pages) {
				continue
			}
			if u.Page < 1 || u.Page > src.pages[u.File-1] {
				u.Page = 0
			}
			u.What = what
			d.Unreadable = append(d.Unreadable, u)
			where := fmt.Sprintf("File %d", u.File)
			if u.Page > 0 && src.pages[u.File-1] > 1 {
				where += fmt.Sprintf(", page %d", u.Page)
			}
			d.Warnings = append(d.Warnings, unreadableWarning(where, what))
		}
	}
	for _, n := range a.Notes {
		if n = strings.TrimSpace(n); n != "" {
			d.Warnings = append(d.Warnings, n)
		}
	}
	pname := strings.TrimSpace(name)
	if pname == "" {
		pname = strings.TrimSpace(a.Product)
	}
	d.Product = domain.Product{Name: pname, Plants: []domain.Plant{}, Components: []domain.Component{}, Operations: []domain.Operation{}}
	if tm != nil {
		d.Product.Family = tm.Family
	}
	for _, p := range d.Plants {
		d.Product.Plants = append(d.Product.Plants, domain.Plant{ID: p.ID, Name: p.Name, Country: p.Country, Capabilities: p.Capabilities})
	}
	for _, r := range d.Components {
		d.Product.Components = append(d.Product.Components, domain.Component{Name: r.Name, MadeIn: r.MadeIn, Plant: r.Plant, Group: r.Group})
	}
	for _, r := range d.Operations {
		d.Product.Operations = append(d.Product.Operations, domain.Operation{Name: r.Name, Plant: r.Plant, Group: r.Group})
	}
	return d
}

// MaxNameRunes is the longest part or operation name the draft keeps: the
// MCP tools' product schema refuses longer names, so a draft predict_origin
// would refuse is never returned (D470; D451's a06 had a 203-character
// operation name from extract_product).
const MaxNameRunes = 200

// shortName cuts n to at most MaxNameRunes runes, at the last space or comma
// when there is one in the second half, and says whether it cut.
func shortName(n string) (string, bool) {
	r := []rune(n)
	if len(r) <= MaxNameRunes {
		return n, false
	}
	r = r[:MaxNameRunes]
	for i := len(r) - 1; i > MaxNameRunes/2; i-- {
		if r[i] == ' ' || r[i] == ',' {
			r = r[:i]
			break
		}
	}
	return strings.TrimRight(string(r), " ,;"), true
}

// unreadableWarning words one unreadable place for the user. The model
// sometimes names the place ("row 7") and sometimes writes a sentence ("The
// descriptions are cut off"), so a sentence is quoted as written instead of
// being forced into "could not read ...".
func unreadableWarning(where, what string) string {
	what = strings.TrimRight(strings.TrimSpace(what), ".")
	if r := []rune(what); len(r) > 0 && unicode.IsUpper(r[0]) && strings.ContainsRune(what, ' ') {
		return fmt.Sprintf("%s, hard to read: %s.", where, what)
	}
	return fmt.Sprintf("%s: could not read %s.", where, what)
}

// truncateAtLine keeps at most n characters of a paragraph and ends on a line
// boundary when the paragraph has lines, so a table is never cut in a row.
func truncateAtLine(p string, n int) string {
	t := corpus.Truncate(p, n)
	if len(t) == len(p) {
		return t
	}
	if i := strings.LastIndexByte(t, '\n'); i > 0 {
		return t[:i]
	}
	return t
}
