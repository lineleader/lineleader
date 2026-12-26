package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/ledger"
)

var (
	duesRowRE  = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	duesCellRE = regexp.MustCompile(`(?s)<t[hd][^>]*>(.*?)</t[hd]>`)
	tagRE      = regexp.MustCompile(`<[^>]*>`)
)

// tableRows returns the text of every cell, row by row, of the first table
// inside the <section> carrying class.
func tableRows(t *testing.T, page, class string) [][]string {
	t.Helper()
	_, section, ok := strings.Cut(page, `<section class="`+class+`">`)
	if !ok {
		t.Fatalf("no section %q in:\n%s", class, page)
	}
	section, _, _ = strings.Cut(section, "</table>")
	var rows [][]string
	for _, row := range duesRowRE.FindAllStringSubmatch(section, -1) {
		var cells []string
		for _, c := range duesCellRE.FindAllStringSubmatch(row[1], -1) {
			text := tagRE.ReplaceAllString(c[1], "")
			cells = append(cells, strings.TrimSpace(strings.ReplaceAll(text, "&#43;", "+")))
		}
		rows = append(rows, cells)
	}
	return rows
}

// rowFor returns the row whose first cell is first.
func rowFor(t *testing.T, rows [][]string, first string) []string {
	t.Helper()
	for _, r := range rows {
		if len(r) > 0 && r[0] == first {
			return r
		}
	}
	t.Fatalf("no row %q in %q", first, rows)
	return nil
}

func getContractsPage(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url + "/ledger/contracts")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /ledger/contracts status = %d, body:\n%s", resp.StatusCode, b)
	}
	return string(b)
}

func TestLedgerDuesComparesBilledWithPublished(t *testing.T) {
	// Seeded: billed 2025 = 7.9298 and 2026 = 8.2235; VGF published 2025 =
	// 7.9298 and 2026 = 8.3142.
	compared := map[string][]string{
		"2025": {"$7.9298", "+$0.0000", "$7.9298"},
		"2026": {"$8.3142", "-$0.0907", "$8.2235"},
	}
	dashes := map[string][]string{
		"2025": {"—", "—", "$7.9298"},
		"2026": {"—", "—", "$8.2235"},
	}
	for name, tc := range map[string]struct {
		resorts []string
		want    map[string][]string
	}{
		"short name and code": {[]string{"Grand Floridian", "VGF"}, compared},
		"any case":            {[]string{" vgf ", "GRAND FLORIDIAN"}, compared},
		"two resorts":         {[]string{"VGF", "BLT"}, dashes},
		"unrecognised":        {[]string{"VGF", "Somewhere"}, dashes},
		"blank":               {[]string{""}, dashes},
		"no contracts":        {nil, dashes},
	} {
		t.Run(name, func(t *testing.T) {
			srv, store := newLedgerTestServer(t)
			defer srv.Close()
			for _, resort := range tc.resorts {
				if _, err := store.AddContract(context.Background(), ledger.Contract{
					Name: "C", HomeResort: resort, AnnualPoints: 120, UseYearMonth: time.April,
				}); err != nil {
					t.Fatal(err)
				}
			}

			rows := tableRows(t, getContractsPage(t, srv.URL), "ledger-dues")
			if got := strings.Join(rows[0][:4], "|"); got != "Use year|Published|Adjustment|Billed" {
				t.Errorf("header = %q", got)
			}
			for year, want := range tc.want {
				got := rowFor(t, rows, year)[1:4]
				if strings.Join(got, "|") != strings.Join(want, "|") {
					t.Errorf("%s = %q, want %q", year, got, want)
				}
			}
			// Projected rows never compare.
			if got := rowFor(t, rows, "2027"); got[1] != "—" || got[2] != "—" {
				t.Errorf("projected 2027 = %q, want dashes", got)
			}
		})
	}
}

// Community aliases resolve to chart codes, and a positive adjustment is
// signed.
func TestLedgerDuesResolvesResortAlias(t *testing.T) {
	srv, store := newLedgerTestServer(t)
	defer srv.Close()
	ctx := context.Background()
	if _, err := store.AddContract(ctx, ledger.Contract{
		Name: "C", HomeResort: "okw", AnnualPoints: 120, UseYearMonth: time.April,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertPublishedDuesRate(ctx, ledger.PublishedDuesRate{
		ResortCode: "CLUB", UseYear: 2026, Rate: 8_000_000,
	}); err != nil {
		t.Fatal(err)
	}

	got := rowFor(t, tableRows(t, getContractsPage(t, srv.URL), "ledger-dues"), "2026")
	if strings.Join(got[1:4], "|") != "$8.0000|+$0.2235|$8.2235" {
		t.Errorf("2026 = %q", got)
	}
}

// matrixCell returns the published-dues matrix cell for a year and column,
// and whether the year has a row at all.
func matrixCell(t *testing.T, page, year, column string) (string, bool) {
	t.Helper()
	rows := tableRows(t, page, "ledger-published-dues")
	col := slices.Index(rows[0], column)
	if col < 0 {
		t.Fatalf("no column %q in %q", column, rows[0])
	}
	for _, r := range rows[1:] {
		if r[0] == year {
			return r[col], true
		}
	}
	return "", false
}

func TestLedgerPublishedDuesMatrix(t *testing.T) {
	srv, _ := newLedgerTestServer(t)
	defer srv.Close()

	page := getContractsPage(t, srv.URL)
	rows := tableRows(t, page, "ledger-published-dues")
	if got := len(rows[0]); got != 1+19 {
		t.Errorf("header has %d cells, want year + 19 resorts: %q", got, rows[0])
	}
	if rows[1][0] != "2027" || rows[2][0] != "2026" {
		t.Errorf("years not newest first: %q, %q", rows[1][0], rows[2][0])
	}
	for _, tc := range []struct{ year, column, want string }{
		{"2026", "Grand Floridian", "$8.3142"},
		{"2026", "Aulani", "$10.9572"},
		{"2026", "Aulani (subsidized)", "$8.2369"},
		{"2026", "Vero Beach (subsidized)", "$11.6859"},
		{"1991", "Grand Floridian", ""}, // a gap stays blank
	} {
		if got, ok := matrixCell(t, page, tc.year, tc.column); !ok || got != tc.want {
			t.Errorf("%s %s = %q (row found %t), want %q", tc.year, tc.column, got, ok, tc.want)
		}
	}
}

func TestLedgerSetPublishedDues(t *testing.T) {
	srv, store := newLedgerTestServer(t)
	defer srv.Close()

	post := func(resort, year, rate string) string {
		t.Helper()
		resp, err := http.PostForm(srv.URL+"/ledger/published-dues?view=contracts",
			url.Values{"resort": {resort}, "year": {year}, "rate": {rate}})
		if err != nil {
			t.Fatal(err)
		}
		out := body(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, body:\n%s", resp.StatusCode, out)
		}
		return out
	}
	stored := func(year int) []ledger.PublishedDuesRate {
		t.Helper()
		all, err := store.ListPublishedDuesRates(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(all, func(r ledger.PublishedDuesRate) bool { return r.UseYear != year })
	}

	out := post("AULV:subsidized", "2030", "9.5")
	if got, _ := matrixCell(t, out, "2030", "Aulani (subsidized)"); got != "$9.5000" {
		t.Errorf("cell = %q", got)
	}
	want := ledger.PublishedDuesRate{ResortCode: "AULV", Subsidized: true, UseYear: 2030, Rate: 9_500_000, Source: "manual"}
	if got := stored(2030); len(got) != 1 || got[0] != want {
		t.Errorf("stored = %+v, want %+v", got, want)
	}

	// Bad input is reported and stores nothing.
	for name, form := range map[string][2]string{
		"unknown resort": {"NOPE", "9"},
		"zero rate":      {"VGF", "0"},
		"unparsable":     {"VGF", "abc"},
	} {
		if out := post(form[0], "2031", form[1]); !strings.Contains(out, `<p class="err">`) {
			t.Errorf("%s: no error shown", name)
		}
	}
	if got := stored(2031); len(got) != 0 {
		t.Errorf("bad input stored %+v", got)
	}

	// A blank rate clears the cell.
	out = post("AULV:subsidized", "2030", " ")
	if _, ok := matrixCell(t, out, "2030", "Aulani (subsidized)"); ok {
		t.Error("2030 row still shown after clearing its only cell")
	}
	if got := stored(2030); len(got) != 0 {
		t.Errorf("stored after blank = %+v", got)
	}
}
