package confidential

import "testing"

// #1210: "Integrated" in the rendered integrated circuits example was read as
// a company, masking the product in the facts and in public precedents.
func TestSemiconductorPartWordsAreNotCompanies(t *testing.T) {
	for _, text := range []string{
		"The merchandise under consideration is a Integrated circuits (flip-chip). The Integrated circuits (flip-chip) is assembled in China using components sourced from South Korea.",
		"The merchandise under consideration is a Integrated circuits (flip-chip). Three similar integrated circuit models; each 12-inch wafer holds 4,761 die with the complete circuit.",
		"Integrated circuit wafers are fabricated in South Korea and diced and packaged in China.",
	} {
		for _, s := range devfixDetect(t, text) {
			if s.Class == ClassCompany || s.Class == ClassPerson {
				t.Errorf("%q: %q read as %s", text, text[s.Start:s.End], s.Class)
			}
		}
	}
	text := "The wafers are bumped by Zephyrine Integrated Holdings Ltd in China."
	if !devfixCovers(text, devfixDetect(t, text), "Zephyrine") {
		t.Errorf("a company with a part word in its name was not detected")
	}
}
