package dvc

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

// TestParsePDF_PublishedCharts parses the published resort charts and checks
// that they match the committed JSON and that every night of the year has
// exactly one rate.
func TestParsePDF_PublishedCharts(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed")
	}
	charts, err := LoadAll("../../data/point-charts")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		year int
		// globs select the resort charts, leaving out the other PDFs
		// published alongside them (cash rates, VDH-TOT).
		globs []string
	}{
		{2027, []string{"2027_*.pdf", "2027-AULV-*.pdf"}},
		{2028, []string{"2028_*.pdf"}},
	} {
		t.Run(strconv.Itoa(tc.year), func(t *testing.T) {
			var pdfs []string
			for _, glob := range tc.globs {
				found, err := filepath.Glob(filepath.Join("../../docs", strconv.Itoa(tc.year), glob))
				if err != nil {
					t.Fatal(err)
				}
				pdfs = append(pdfs, found...)
			}
			if len(pdfs) != 17 {
				t.Fatalf("found %d PDFs, want 17", len(pdfs))
			}
			committed := map[string]*ResortChart{}
			for _, c := range charts {
				if c.Year == tc.year {
					committed[c.ResortCode] = c
				}
			}
			checkCharts(t, tc.year, pdfs, committed)
		})
	}
}

func checkCharts(t *testing.T, year int, pdfs []string, committed map[string]*ResortChart) {
	for _, pdf := range pdfs {
		t.Run(filepath.Base(pdf), func(t *testing.T) {
			chart, err := ParsePDF(pdf)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(chart, committed[chart.ResortCode]) {
				t.Errorf("parsed chart differs from committed %d_%s.json", chart.Year, chart.ResortCode)
			}
			for day := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC); day.Year() == year; day = day.AddDate(0, 0, 1) {
				covering := 0
				for _, s := range chart.Seasons {
					for _, p := range s.Periods {
						ok, err := p.Contains(day)
						if err != nil {
							t.Fatal(err)
						}
						if ok {
							covering++
						}
					}
				}
				if covering != 1 {
					t.Errorf("%s is in %d travel periods, want 1", day.Format("2006-01-02"), covering)
				}
			}
			for i, s := range chart.Seasons {
				if len(s.SunThu) != len(chart.Columns) || len(s.FriSat) != len(chart.Columns) {
					t.Errorf("season %d has %d/%d rates for %d columns", i, len(s.SunThu), len(s.FriSat), len(chart.Columns))
				}
			}
		})
	}
}
