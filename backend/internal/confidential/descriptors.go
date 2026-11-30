package confidential

import (
	"regexp"
	"strings"
	"unicode"
)

// These are ordinary component, function and process heads, not names from a
// case. A phrase must consist entirely of domain words and contain a head;
// modifiers alone (for example Universal) cannot suppress an entity.
var technicalHeads = descriptorWords(`
 motherboard mainboard daughterboard backplane circuit circuitry pcb wafer semiconductor transistor diode capacitor resistor
 microprocessor processor chipset chip memory controller connector socket plug port terminal adapter converter transformer
 sensor actuator transceiver receiver transmitter interface ethernet usb hdmi uart asynchronous synchronous
 ratchet wrench spanner handle extension screwdriver drill shaft gear gearbox camshaft crankshaft piston bearing hydraulic pneumatic
 solder soldering soldered lithography photolithography stereolithography etching plasma anodizing plating coating curing sintering
 extrusion injection compression lamination vulcanization vulcanizing annealing tempering polishing grinding
 filtration distillation polymerization blending solution solvent resin polymer monomer pigment adhesive catalyst reagent
 inspection testing calibration metrology encapsulation passivation packaging specification specifications sla cnc
`)

var technicalModifiers = descriptorWords(`
 micro mini nano ultra infrared ultraviolet electro mechanical electrical electronic optical digital analog serial parallel
 printed integrated automated automatic universal surface mount input output masked production processing manufacturing
 manufacture fabrication fabricated operation operations primary intermediate secondary key inspected tested calibrated
 extruded laminated machined
`)

// technicalAnchors are concrete component, process or function words added
// with the technical-phrase correction. They qualify a phrase only beside at
// least one other word. genericHeads and genericModifiers are container or
// subject words: they may complete a phrase but never make it technical, so
// "Integrated Systems" or "Water Systems" (a supplier name) stays redacted.
var technicalAnchors = descriptorWords(`
 holder holders filter filters treatment purification disinfection sterilization led lamp lamps uva uvb uvc explanatory
`)

var genericHeads = descriptorWords(`system systems technology technologies set sets`)

var genericModifiers = descriptorWords(`carbon water`)

func descriptorWords(text string) map[string]bool {
	words := map[string]bool{}
	for _, word := range strings.Fields(text) {
		words[word] = true
	}
	return words
}

var rePublicRulingLabel = regexp.MustCompile(`(?i)\b(?:(?:earlier|prior|related)\s+)?CBP\s+(?:rulings?|holdings?)\b`)

// reUVBand joins the ultraviolet band designators (UV-A, UV-B, UV-C) into one
// word; any other hyphenated letter is split as before and fails as unknown.
var reUVBand = regexp.MustCompile(`\buv-([abc])\b`)

func technicalDescriptor(text string) bool {
	if len(text) == 0 || len(text) > maxEntityBytes {
		return false
	}
	text = reUVBand.ReplaceAllString(strings.ToLower(text), "uv$1")
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) == 0 || len(words) > 8 {
		return false
	}
	head, technical, generic, anchor := false, false, false, false
	for _, word := range words {
		switch {
		case technicalHeads[word]:
			head, technical, anchor = true, true, true
		case technicalAnchors[word]:
			head, technical, anchor = true, true, true
			if len(words) < 2 {
				return false
			}
		case genericHeads[word]:
			head, generic = true, true
		case genericModifiers[word]:
			technical, generic = true, true
		case technicalModifiers[word]:
			technical = true
		case tradeWords[word]:
			head = true
		default:
			return false
		}
	}
	return head && technical && (anchor || !generic)
}

func declaredDescriptor(text string) bool {
	if len(text) > maxEntityBytes {
		return false
	}
	text = strings.Trim(text, " .")
	match := rePublicRulingLabel.FindStringIndex(text)
	return technicalDescriptor(text) || allTradeWords(text) || (match != nil && match[0] == 0 && match[1] == len(text))
}
