package confidential_test

import (
	"strings"
	"testing"
)

// partyNames are the made-up supplier and contact names the table tests put
// in party columns.
var partyNames = []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh", "Quillfeather", "Wren"}

// leftOutOrRefused is the rule for untyped party table text: it is refused,
// or its supplier and contact details are left out and none of them is sent.
func leftOutOrRefused(t *testing.T, name string, err error, out string) {
	t.Helper()
	if err != nil {
		return
	}
	for _, n := range partyNames {
		if strings.Contains(out, n) {
			t.Errorf("%s: party name %q was sent: %q", name, n, out)
		}
	}
}
