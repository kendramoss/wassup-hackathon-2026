package domain

import (
	"os"
	"testing"
)

func TestISOCountryTableIsTheJapanEngineTable(t *testing.T) {
	want, err := os.ReadFile("../jpengine/countries_un_m49.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != isoCountryTSV {
		t.Fatal("iso3166_countries.tsv differs from jpengine/countries_un_m49.tsv")
	}
}

func TestISOCountry(t *testing.T) {
	for _, s := range []string{"Greece", "Serbia", "Bulgaria", "Croatia", "Cyprus", "Russia", "Norway", "Japan", "Viet Nam", "GR", "SRB", "Greece/Serbia", "United States"} {
		if !ISOCountry(s) {
			t.Errorf("%q not a country", s)
		}
	}
	for _, s := range []string{"", "Bellweather Ostrander", "Tarquin Oddleigh", "Casting", "Contact Spring", "Greece Bellweather"} {
		if ISOCountry(s) {
			t.Errorf("%q is a country", s)
		}
	}
}
