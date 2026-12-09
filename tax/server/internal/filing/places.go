package filing

import (
	"slices"
	"strings"
)

// Foreign is the place code for an address outside the United States and
// its territories. Pass it also for anyone who files Form 2555 or 4563 or is
// a dual-status alien: the IRS tables send them to the same row.
const Foreign = "FOREIGN"

// Place kinds.
const (
	PlaceState     = "state"     // the 50 states and the District of Columbia
	PlaceTerritory = "territory" // American Samoa, Guam, the Northern Mariana Islands, Puerto Rico, the U.S. Virgin Islands
	PlaceMilitary  = "military"  // APO, FPO and DPO addresses (AA, AE, AP)
	PlaceForeign   = "foreign"
)

// Place is somewhere a household can live, as the lookups take it. The codes
// are the two-letter codes the household file keeps, plus Foreign.
type Place struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

var places = func() []Place {
	var out []Place
	add := func(kind string, pairs ...string) {
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, Place{Code: pairs[i], Name: pairs[i+1], Kind: kind})
		}
	}
	add(PlaceState,
		"AL", "Alabama", "AK", "Alaska", "AZ", "Arizona", "AR", "Arkansas", "CA", "California",
		"CO", "Colorado", "CT", "Connecticut", "DE", "Delaware", "DC", "District of Columbia",
		"FL", "Florida", "GA", "Georgia", "HI", "Hawaii", "ID", "Idaho", "IL", "Illinois",
		"IN", "Indiana", "IA", "Iowa", "KS", "Kansas", "KY", "Kentucky", "LA", "Louisiana",
		"ME", "Maine", "MD", "Maryland", "MA", "Massachusetts", "MI", "Michigan", "MN", "Minnesota",
		"MS", "Mississippi", "MO", "Missouri", "MT", "Montana", "NE", "Nebraska", "NV", "Nevada",
		"NH", "New Hampshire", "NJ", "New Jersey", "NM", "New Mexico", "NY", "New York",
		"NC", "North Carolina", "ND", "North Dakota", "OH", "Ohio", "OK", "Oklahoma", "OR", "Oregon",
		"PA", "Pennsylvania", "RI", "Rhode Island", "SC", "South Carolina", "SD", "South Dakota",
		"TN", "Tennessee", "TX", "Texas", "UT", "Utah", "VT", "Vermont", "VA", "Virginia",
		"WA", "Washington", "WV", "West Virginia", "WI", "Wisconsin", "WY", "Wyoming")
	add(PlaceTerritory,
		"AS", "American Samoa", "GU", "Guam", "MP", "Northern Mariana Islands", "PR", "Puerto Rico",
		"VI", "U.S. Virgin Islands")
	add(PlaceMilitary, "AA", "Armed Forces Americas", "AE", "Armed Forces Europe", "AP", "Armed Forces Pacific")
	add(PlaceForeign, Foreign, "A foreign country")
	return out
}()

var placeIndex = func() map[string]Place {
	m := make(map[string]Place, len(places))
	for _, p := range places {
		m[p.Code] = p
	}
	return m
}()

// Places lists every place the lookups take: the 50 states and the District
// of Columbia, the five territories, the three military and diplomatic mail
// codes, and Foreign.
func Places() []Place { return slices.Clone(places) }

// PlaceOf turns an address as the household file keeps it (a two-letter
// state code, and a country only for a foreign address) into a place code.
func PlaceOf(state, country string) string {
	switch strings.ToUpper(strings.TrimSpace(country)) {
	case "", "US", "USA", "U.S.", "U.S.A.", "UNITED STATES", "UNITED STATES OF AMERICA":
		return strings.ToUpper(strings.TrimSpace(state))
	}
	return Foreign
}

func placeFor(code string) (Place, bool) {
	p, ok := placeIndex[strings.ToUpper(strings.TrimSpace(code))]
	return p, ok
}
