package domain

import (
	_ "embed"
	"strings"
)

// countryNames is the country table the website's country picker uses
// (frontend/src/lib/countries.ts, the keys of countryCodes; a test keeps the
// two equal). Aliases are kept as written there; KnownCountry normalises.
var countryNames = []string{
	"Argentina", "Australia", "Austria", "Bangladesh", "Belgium", "Brazil", "Cambodia", "Canada", "Chile", "China", "Colombia",
	"Costa Rica", "Czech Republic", "Czechia", "Denmark", "Dominican Republic", "European Union", "Egypt", "El Salvador", "Finland",
	"France", "Germany", "Guatemala", "Honduras", "Hong Kong", "Hungary", "India", "Indonesia", "Ireland", "Israel", "Italy", "Japan",
	"Jordan", "Korea", "South Korea", "Republic of Korea", "Laos", "Malaysia", "Mexico", "Morocco", "Netherlands", "New Zealand",
	"Nicaragua", "Norway", "Pakistan", "Peru", "Philippines", "Poland", "Portugal", "Romania", "Singapore", "Slovakia", "Slovenia",
	"South Africa", "Spain", "Sri Lanka", "Sweden", "Switzerland", "Taiwan", "Thailand", "Tunisia", "Turkey", "Ukraine",
	"United Arab Emirates", "United Kingdom", "UK", "United States", "USA", "Vietnam", "Viet Nam",
}

// CountryTable is the picker's table, as written.
func CountryTable() []string { return append([]string(nil), countryNames...) }

var knownCountries = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range countryNames {
		if n == "European Union" { // a customs union, not a country where a part is made
			continue
		}
		m[NormalizeCountry(n)] = true
	}
	return m
}()

// KnownCountry reports whether s names a country of the table (after
// NormalizeCountry), and returns its canonical name.
func KnownCountry(s string) (string, bool) {
	n := NormalizeCountry(s)
	return n, n != "" && knownCountries[n]
}

// isoCountries is the full ISO 3166-1 table: alpha-2, alpha-3, UN M49 code and
// English name, one country per line. It is the same file the Japan engine
// pins as its closed country list (jpengine/countries_un_m49.tsv); a test keeps
// the two byte-equal. Unlike the picker table above it names every country, so
// a closed validator may use it to tell a country cell from a name.
//
//go:embed iso3166_countries.tsv
var isoCountryTSV string

var isoCountries = func() map[string]bool {
	m := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(isoCountryTSV), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		m[strings.ToUpper(f[0])] = true
		m[strings.ToUpper(f[1])] = true
		if n := NormalizeCountry(f[3]); n != "" {
			m[strings.ToLower(n)] = true
		}
	}
	for _, short := range isoShortForms {
		m[strings.ToLower(NormalizeCountry(short))] = true
	}
	return m
}()

// isoShortForms are the everyday names of countries whose ISO English name is
// a long form ("Russian Federation", "Iran (Islamic Republic of)"). They only
// add spellings of countries the table already holds.
var isoShortForms = []string{
	"Russia", "Iran", "Syria", "Bolivia", "Venezuela", "Tanzania", "Moldova", "Palestine", "Brunei", "Macau", "Macao",
	"North Korea", "Vatican City", "Micronesia", "Laos", "Hong Kong", "Cape Verde", "Ivory Coast", "East Timor",
	"Swaziland", "Czechia", "Turkey", "Congo-Kinshasa", "Congo-Brazzaville", "Bahamas", "Gambia", "Netherlands",
}

// ISOCountry reports whether s is an ISO 3166-1 country name or alpha-2 or
// alpha-3 code (each part of an "A/B" origin must be one).
func ISOCountry(s string) bool {
	n := NormalizeCountry(s)
	if n == "" {
		return false
	}
	for _, part := range CountryParts(n) {
		if !isoCountries[strings.ToLower(part)] && !isoCountries[strings.ToUpper(strings.TrimSpace(s))] {
			return false
		}
	}
	return true
}
