package httpapi

import (
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// #1319: a plan priced on duty with some group costs not given says so.
func TestNetTextNamesCostsNotGiven(t *testing.T) {
	yes := true
	p := domain.Plan{NetPriced: &yes, NetYear: 360000, CostsNotGiven: []string{"pcba", "motor_fan_assembly"}}
	got := netText(p)
	if !strings.Contains(got, "net $360000/yr") || !strings.Contains(got, "pcba, motor_fan_assembly") || !strings.Contains(got, "not counted") {
		t.Errorf("got %q", got)
	}
	p.CostsNotGiven = nil
	if got := netText(p); got != "net $360000/yr" {
		t.Errorf("fully priced: got %q", got)
	}
}
