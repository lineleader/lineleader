package ledger

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
)

// publishedFor returns the stored published rates for one resort/subsidy pair,
// in List order.
func publishedFor(t *testing.T, s *Store, code string, subsidized bool) []PublishedDuesRate {
	t.Helper()
	all, err := s.ListPublishedDuesRates(context.Background())
	if err != nil {
		t.Fatalf("ListPublishedDuesRates: %v", err)
	}
	var out []PublishedDuesRate
	for _, r := range all {
		if r.ResortCode == code && r.Subsidized == subsidized {
			out = append(out, r)
		}
	}
	return out
}

func TestPublishedDuesRatesSeededAndOrdered(t *testing.T) {
	s := openTestStore(t)

	got, err := s.ListPublishedDuesRates(context.Background())
	if err != nil {
		t.Fatalf("ListPublishedDuesRates: %v", err)
	}
	ordered := slices.IsSortedFunc(got, func(a, b PublishedDuesRate) int {
		return cmp.Or(
			strings.Compare(a.ResortCode, b.ResortCode),
			cmp.Compare(boolInt(a.Subsidized), boolInt(b.Subsidized)),
			cmp.Compare(a.UseYear, b.UseYear),
		)
	})
	if !ordered {
		t.Error("rates are not ordered by resort code, subsidized, use year")
	}
	want := PublishedDuesRate{ResortCode: "VGF", UseYear: 2026, Rate: 8_314_200, Source: "dvcshop.com 2027 dues article"}
	if !slices.Contains(got, want) {
		t.Errorf("seeded rates missing %+v", want)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestPublishedDuesRateUpsertAndDelete(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	before := publishedFor(t, s, "VERO", false)

	// The subsidized rate is a separate key from the standard one.
	d := PublishedDuesRate{ResortCode: "VERO", Subsidized: true, UseYear: 2040, Rate: 12_000_000, Source: "manual"}
	for _, rate := range []Micros{12_000_000, 13_000_000} {
		d.Rate = rate
		if err := s.UpsertPublishedDuesRate(ctx, d); err != nil {
			t.Fatalf("UpsertPublishedDuesRate: %v", err)
		}
		got := publishedFor(t, s, "VERO", true)
		if got[len(got)-1] != d {
			t.Fatalf("after upsert, last row = %+v, want %+v", got[len(got)-1], d)
		}
	}
	if got := publishedFor(t, s, "VERO", false); !slices.Equal(got, before) {
		t.Errorf("standard rates changed: %+v", got)
	}

	if err := s.DeletePublishedDuesRate(ctx, "VERO", true, 2040); err != nil {
		t.Fatalf("DeletePublishedDuesRate: %v", err)
	}
	got := publishedFor(t, s, "VERO", true)
	if got[len(got)-1].UseYear == 2040 {
		t.Errorf("2040 still present after delete")
	}
}

func TestUpsertPublishedDuesRateRejectsBadInput(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	before, err := s.ListPublishedDuesRates(ctx)
	if err != nil {
		t.Fatal(err)
	}

	for name, d := range map[string]PublishedDuesRate{
		"empty resort":  {ResortCode: " ", UseYear: 2030, Rate: 1},
		"zero rate":     {ResortCode: "VGF", UseYear: 2030},
		"negative rate": {ResortCode: "VGF", UseYear: 2030, Rate: -1},
		"short year":    {ResortCode: "VGF", UseYear: 30, Rate: 1},
		"long year":     {ResortCode: "VGF", UseYear: 20300, Rate: 1},
	} {
		if err := s.UpsertPublishedDuesRate(ctx, d); err == nil {
			t.Errorf("%s: UpsertPublishedDuesRate(%+v) = nil, want error", name, d)
		}
	}

	after, err := s.ListPublishedDuesRates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, after) {
		t.Errorf("rejected input changed the table")
	}
}
