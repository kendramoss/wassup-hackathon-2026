package confidential_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// #1332: a plant named only by a country and a generic party word ("China
// suppliers", the usual label for bought-in parts) is not a supplier column.
// A real company name in the same place is still refused.

func TestCountryPartyLabelIsNotRefused(t *testing.T) {
	texts := []string{
		"plant_id,country,name,address,type\nChina suppliers,China,China suppliers,,plant\nP1,Vietnam,Hanoi plant,,plant\n",
		"Plant | Country | Share\nChina suppliers | China | 40%\nVietnam vendor | Vietnam | 60%\n",
		"Vietnam Vendors; Vietnam; 60%\n",
		"Plant | Country\nUnited States supplier | United States\nSouth Korea manufacturers | Korea\n",
		"Suppliers (China)\n\nPart | Qty\nHousing | 4\n",
		// The facts the page writes with no product type (#1332).
		"Parts:\n- lens: made in China at China suppliers, China\n- lamp base: made in Vietnam from Vietnam vendors, Vietnam\n\nPlants:\n- China suppliers, China; capabilities: lens, base\n",
	}
	for i, text := range texts {
		if out, err := projectLegacy(t, "c1332ok"+strconv.Itoa(i), text); err != nil {
			t.Errorf("legacy %d: refused (%v): %q", i, err, out)
		}
		// Raw document text has other refusals of its own; only the table
		// rule is in question here.
		if out, err := matrixRaw(t, "c1332okr"+strconv.Itoa(i), text); errors.Is(err, confidential.ErrTabularParty) {
			t.Errorf("raw %d: refused as a table (%v): %q", i, err, out)
		}
	}
}

func TestCompanyPartyNameIsStillRefused(t *testing.T) {
	texts := []string{
		"Plant | Country\nShenzhen Brightway suppliers | China\n",
		"Plant | Country\nChina suppliers Ltd | China\n",
		"Plant | Country\nChina Supplier Brightway | China\n",
		"Plant | Supplier\nChina suppliers | Bellweather Ostrander\n",
		"Plant | Country\nChina contact | China\n",
		"Part | Vendor | Qty\nHousing | Tarquin Oddleigh | 4\n",
		"Parts:\n- lens: made in China at Brightway China suppliers, China\n",
		"Parts:\n- lens: made in China at China suppliers Ltd, China\n",
		"Parts:\n- lens: supplier Tarquin Oddleigh at China suppliers, China\n",
	}
	for i, text := range texts {
		out, err := projectLegacy(t, "c1332no"+strconv.Itoa(i), text)
		leftOutOrRefused(t, "legacy "+strconv.Itoa(i), err, out)
		if err == nil && (strings.Contains(out, "Brightway") || strings.Contains(out, "Ltd") || strings.Contains(out, "contact")) {
			t.Errorf("legacy %d: a company party name was sent: %q", i, out)
		}
		out, err = matrixRaw(t, "c1332nor"+strconv.Itoa(i), text)
		leftOutOrRefused(t, "raw "+strconv.Itoa(i), err, out)
		if err == nil && (strings.Contains(out, "Brightway") || strings.Contains(out, "Ltd") || strings.Contains(out, "contact")) {
			t.Errorf("raw %d: a company party name was sent: %q", i, out)
		}
	}
}
