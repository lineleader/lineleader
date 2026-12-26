package dvc

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// TestParsePDF_2028 parses the published 2028 charts and checks that they match
// the committed JSON and that every night of the year has exactly one rate.
func TestParsePDF_2028(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed")
	}
	pdfs, err := filepath.Glob("../../docs/2028/2028_*.pdf")
	if err != nil || len(pdfs) != 17 {
		t.Fatalf("found %d PDFs (err %v), want 17", len(pdfs), err)
	}
	charts, err := LoadAll("../../data/point-charts")
	if err != nil {
		t.Fatal(err)
	}
	committed := map[string]*ResortChart{}
	for _, c := range charts {
		if c.Year == 2028 {
			committed[c.ResortCode] = c
		}
	}

	for _, pdf := range pdfs {
		t.Run(filepath.Base(pdf), func(t *testing.T) {
			chart, err := ParsePDF(pdf)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(chart, committed[chart.ResortCode]) {
				t.Errorf("parsed chart differs from committed %d_%s.json", chart.Year, chart.ResortCode)
			}
			for day := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC); day.Year() == 2028; day = day.AddDate(0, 0, 1) {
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
