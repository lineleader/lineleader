package web

import (
	"slices"
	"strings"

	"github.com/lineleader/lineleader/internal/ledger"
)

// resort identifies a DVC resort for the published-dues views.
type resort struct {
	Code    string // the point charts' resort_code
	Name    string // short name
	Aliases []string
}

// resorts is every resort with published dues, ordered by short name.
var resorts = []resort{
	{Code: "AKV", Name: "Animal Kingdom"},
	{Code: "AULV", Name: "Aulani", Aliases: []string{"AUL"}},
	{Code: "BLT", Name: "Bay Lake Tower"},
	{Code: "BCV", Name: "Beach Club"},
	{Code: "BWALK", Name: "BoardWalk", Aliases: []string{"BWV"}},
	{Code: "VWL", Name: "Boulder Ridge", Aliases: []string{"BRV"}},
	{Code: "WCC", Name: "Copper Creek", Aliases: []string{"CCV"}},
	{Code: "VDH", Name: "Disneyland Hotel"},
	{Code: "CFW", Name: "Fort Wilderness Cabins"},
	{Code: "GCAL", Name: "Grand Californian", Aliases: []string{"VGC"}},
	{Code: "VGF", Name: "Grand Floridian"},
	{Code: "HH", Name: "Hilton Head", Aliases: []string{"HHI"}},
	{Code: "CLUB", Name: "Old Key West", Aliases: []string{"OKW"}},
	{Code: "POLYV", Name: "Polynesian", Aliases: []string{"PVB"}},
	{Code: "RVA", Name: "Riviera", Aliases: []string{"RIV"}},
	{Code: "SSR", Name: "Saratoga Springs"},
	{Code: "VERO", Name: "Vero Beach", Aliases: []string{"VB"}},
}

// resortCode resolves free-text resort input — a code, community alias or
// short name, in any case — to its code, or "" if unrecognised.
func resortCode(text string) string {
	text = strings.TrimSpace(text)
	matches := func(s string) bool { return strings.EqualFold(s, text) }
	for _, r := range resorts {
		if matches(r.Code) || matches(r.Name) || slices.ContainsFunc(r.Aliases, matches) {
			return r.Code
		}
	}
	return ""
}

// homeResortCode is the one resort every contract resolves to, or "" when
// there are no contracts, they disagree, or any of them is unrecognised.
func homeResortCode(contracts []ledger.Contract) string {
	home := ""
	for i, c := range contracts {
		code := resortCode(c.HomeResort)
		if i > 0 && code != home {
			return ""
		}
		home = code
	}
	return home
}

// homePublishedRates is the standard (non-subsidized) published rate by use
// year for the contracts' home resort; empty when there isn't exactly one.
func homePublishedRates(contracts []ledger.Contract, published []ledger.PublishedDuesRate) map[int]ledger.Micros {
	home := homeResortCode(contracts)
	rates := map[int]ledger.Micros{}
	for _, p := range published {
		if p.ResortCode == home && !p.Subsidized {
			rates[p.UseYear] = p.Rate
		}
	}
	return rates
}

// signedRate is ledger.FormatRate with an explicit leading sign.
func signedRate(m ledger.Micros) string {
	if m < 0 {
		return "-" + ledger.FormatRate(-m)
	}
	return "+" + ledger.FormatRate(m)
}
