package planner

import (
	"fmt"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// Render writes a product's facts in the style of a CBP ruling request, so the
// engine reads plans the way it reads real cases: which components are
// produced in which country, processing detail only for the operation groups
// in detail (the groups a plan moves; CBP restates the new in-house work in
// that detail, e.g. N357771), and the final assembly. Output depends only on
// its inputs: groups in template order, components in product order.
//
// The first heat-gun run rendered processing detail for every group, which
// made the engine call the 2022 setup Thai (CBP held China); see
// docs/DECISIONS.md D16. For families written from many rulings, template
// operations can be the union of different products' processes; those
// templates set UnionDefaultOperations, and a product that supplies no
// operations gets a neutral statement rather than another product's parts
// (issue #392, D264).
func Render(p domain.Product, t Template, detail ...string) string {
	var b strings.Builder
	p = groupFinalAssembly(p, t)
	final := finalAssemblyCountry(p, t)
	fmt.Fprintf(&b, "The merchandise under consideration is a %s.", p.Name)
	if p.Description != "" {
		fmt.Fprintf(&b, " %s", strings.TrimSpace(p.Description))
	}
	if final != "" {
		fmt.Fprintf(&b, " The %s is assembled in %s using components sourced from %s.", p.Name, final, joinAnd(componentCountries(p)))
	}
	b.WriteString("\n\n")

	// Where each component is made, grouped by country in first-seen order.
	byCountry, order := map[string][]string{}, []string{}
	for _, c := range p.Components {
		if _, ok := byCountry[c.MadeIn]; !ok {
			order = append(order, c.MadeIn)
		}
		byCountry[c.MadeIn] = append(byCountry[c.MadeIn], c.Name)
	}
	for i, country := range order {
		verb := "are produced in"
		if i > 0 {
			verb = "are sourced from"
		}
		if country == final {
			verb = "are produced in"
		}
		fmt.Fprintf(&b, "The %s %s %s. ", joinAnd(byCountry[country]), verb, country)
	}

	// Processing detail for the groups in detail, in template order.
	want := map[string]bool{}
	for _, d := range detail {
		want[d] = true
	}
	for _, g := range t.Groups {
		if !want[g.ID] || g.ID == "final_assembly" {
			continue
		}
		plant, ok := groupPlant(p, g.ID)
		if !ok {
			continue
		}
		subject := strings.ToLower(g.Name[:1]) + g.Name[1:]
		if comps := groupComponents(p, g.ID); len(comps) > 0 {
			subject = joinAnd(comps)
		}
		// Supplied product operations win; the template's are the default
		// only when the product states none for the group.
		ops, note := g.Operations, templateAssumption
		if custom := groupOperations(p, g.ID); len(custom) > 0 {
			ops, note = custom, ""
		}
		if t.UnionDefaultOperations && note != "" {
			ops = nil
		}
		fmt.Fprintf(&b, "\n\nIn %s, the %s will be produced in-house%s.", plant.Country, subject, opsClause(ops, note))
	}
	if g, ok := t.Group("final_assembly"); ok && final != "" {
		ops, note := g.Operations, templateAssumption
		if custom := groupOperations(p, "final_assembly"); len(custom) > 0 {
			ops, note = custom, ""
		}
		if t.UnionDefaultOperations && note != "" {
			ops = nil
		}
		fmt.Fprintf(&b, "\n\nFinal assembly in %s%s.", final, opsClause(ops, note))
	}
	return strings.TrimSpace(b.String()) + "\n"
}

// groupFinalAssembly puts an ungrouped assembly operation in the template's
// final_assembly group when that group has nothing else, so a typed product
// whose only step is "Final assembly" still states where it is assembled.
func groupFinalAssembly(p domain.Product, t Template) domain.Product {
	if _, ok := t.Group("final_assembly"); !ok {
		return p
	}
	if _, ok := groupPlant(p, "final_assembly"); ok {
		return p
	}
	ops := append([]domain.Operation(nil), p.Operations...)
	changed := false
	for i, o := range ops {
		if o.Group == "" && o.Plant != "" && strings.Contains(strings.ToLower(o.Name), "assembl") {
			if _, ok := p.PlantByID(o.Plant); ok {
				ops[i].Group, changed = "final_assembly", true
			}
		}
	}
	if !changed {
		return p
	}
	p.Operations = ops
	return p
}

// templateAssumption labels operations that come from the product-family
// template rather than from the product, so they read as an assumption and not
// as a supplied fact.
const templateAssumption = " (assumed from the product-family template; no operations were supplied for this group)"

// Apply returns a copy of p with each moved group's components and operations
// at the destination plant (components then count as made in its country).
func Apply(p domain.Product, m domain.Move) domain.Product {
	out := p
	out.Components = append([]domain.Component(nil), p.Components...)
	out.Operations = append([]domain.Operation(nil), p.Operations...)
	for _, gm := range m {
		plant, ok := p.PlantByID(gm.ToPlant)
		if !ok {
			continue
		}
		for i := range out.Components {
			if out.Components[i].Group == gm.Group {
				out.Components[i].Plant, out.Components[i].MadeIn = plant.ID, plant.Country
			}
		}
		for i := range out.Operations {
			if out.Operations[i].Group == gm.Group {
				out.Operations[i].Plant = plant.ID
			}
		}
	}
	return out
}

// groupPlant is where a group is performed now: the plant of its operations,
// else of its components.
func groupPlant(p domain.Product, group string) (domain.Plant, bool) {
	for _, o := range p.Operations {
		if o.Group == group {
			return p.PlantByID(o.Plant)
		}
	}
	for _, c := range p.Components {
		if c.Group == group && c.Plant != "" {
			return p.PlantByID(c.Plant)
		}
	}
	return domain.Plant{}, false
}

func groupComponents(p domain.Product, group string) []string {
	var out []string
	for _, c := range p.Components {
		if c.Group == group {
			out = append(out, c.Name)
		}
	}
	return out
}

func groupOperations(p domain.Product, group string) []string {
	var out []string
	for _, o := range p.Operations {
		if o.Group == group {
			out = append(out, o.Name)
		}
	}
	return out
}

func finalAssemblyCountry(p domain.Product, t Template) string {
	if pl, ok := groupPlant(p, "final_assembly"); ok {
		return pl.Country
	}
	return ""
}

func componentCountries(p domain.Product) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range p.Components {
		if !seen[c.MadeIn] {
			seen[c.MadeIn] = true
			out = append(out, c.MadeIn)
		}
	}
	return out
}

func joinAnd(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	case 2:
		return xs[0] + " and " + xs[1]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

func joinOps(ops []string) string { return strings.Join(ops, "; ") }

// opsClause appends the operations only when there are any. For a family
// whose template defaults are the union of several products' processes, a
// product that supplied none gets the assumption label alone: the named
// components are still said to be made at the target, but no other product's
// parts or processes are asserted as facts (issue #392, D264).
func opsClause(ops []string, note string) string {
	if len(ops) == 0 {
		return note
	}
	return ": " + joinOps(ops) + note
}

// ClassificationNote is a paragraph that states the tariff codes the
// product gives: the finished good's and each component's that has one, in
// product order, labelled as the product's own and unverified. It is "" when
// the product gives no code. The Part 102 engine applies the 102.20 tariff
// shifts to these codes; Render alone does not state them, so the engine
// had to guess every classification (D590). Plan searches on a Part 102
// case add it to the engine's facts only since D602 (Options.CodesInFacts;
// D640: not the precedent check, near-miss advice or the broker draft).
func ClassificationNote(p domain.Product) string {
	var parts []string
	if c := strings.TrimSpace(p.HTS); c != "" {
		parts = append(parts, fmt.Sprintf("the %s (the finished good), %s", p.Name, c))
	}
	for _, c := range p.Components {
		if code := strings.TrimSpace(c.HTS); code != "" {
			parts = append(parts, fmt.Sprintf("the %s (made in %s), %s", c.Name, c.MadeIn, code))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "\nTariff classifications given with the product (HTSUS; the product's own codes, not verified by CBP): " + strings.Join(parts, "; ") + ".\n"
}
