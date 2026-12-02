package confidential

import (
	"testing"
)

// Live (#1165, #1166): electronics part words were read as people, which
// blocked the LED tub light draft and leaked a token into the Origin page.
func TestElectronicsPartPhrasesAreNotPeople(t *testing.T) {
	for _, text := range []string{
		"The LED Printed Circuit Board Assembly (PCBA)",
		"LED Printed Circuit Board Assembly (PCBA)",
		"LED printed Circuit Board (PCBA) and Chinese-origin housing components",
		"LED light PCBA SMT assembly origin",
		"LED light PCBA SMT Thailand China",
		"In Variant A, all major components of the LED tub light are made in China",
		"do not substantially transform the Chinese-origin PCBA and components",
		"In Variant B, the LED PCBA is made in Thailand",
	} {
		for _, s := range devfixDetect(t, text) {
			if s.Class == ClassPerson {
				t.Errorf("%q: %q read as a person", text, text[s.Start:s.End])
			}
		}
	}
}
