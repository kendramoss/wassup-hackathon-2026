package media

import "testing"

// #1318: group codes with underscores can be confirmed by the second reading,
// and a tall, narrow dash (a vertical cell border) is not kept as a word.
func TestPlainWordAcceptsUnderscoreCodes(t *testing.T) {
	for s, want := range map[string]bool{
		"switch": true, "cord_knobs_covers": true, "final_assembly": true, "motor_fan_assembly;": true,
		"Pl": false, "P1": false, "_cord": false, "cord_": false, "a__b": false, "HG_1001": false, "—_cord_knobs_covers": false,
	} {
		if got := plainWord(s); got != want {
			t.Errorf("plainWord(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestTallNarrowDashIsACellBorder(t *testing.T) {
	const lineH = 30
	border := word{text: "—", conf: 6, w: 14, h: 38}
	if !gridArtefact(border, lineH) {
		t.Error("a dash 14 wide and 38 tall beside 30px text is a vertical border")
	}
	for _, w := range []word{
		{text: "—", conf: 40, w: 20, h: 4},  // a real dash: wide and flat
		{text: "-", conf: 40, w: 10, h: 25}, // not taller than the text
		{text: "—", conf: 90, w: 14, h: 38}, // confident: kept
	} {
		if gridArtefact(w, lineH) {
			t.Errorf("%+v must stay a word", w)
		}
	}
}
