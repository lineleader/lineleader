package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestResortEmblem_EveryChartResortIsDistinct proves every resort the shipped
// point charts name gets its own emblem, so a new chart cannot silently fall
// back or collide.
func TestResortEmblem_EveryChartResortIsDistinct(t *testing.T) {
	files, err := filepath.Glob("../../data/point-charts/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("finding point charts: %d files, %v", len(files), err)
	}

	names := map[string]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var chart struct {
			ResortName string `json:"resort_name"`
		}
		if err := json.Unmarshal(raw, &chart); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		names[chart.ResortName] = true
	}

	icons, hues := map[string]string{}, map[int]string{}
	for name := range names {
		e := resortEmblem(name)
		if e == fallbackEmblem {
			t.Errorf("%q got the fallback emblem", name)
			continue
		}
		if other, ok := icons[e.Icon]; ok {
			t.Errorf("%q and %q share icon %s", name, other, e.Icon)
		}
		if other, ok := hues[e.Hue]; ok {
			t.Errorf("%q and %q share hue %d", name, other, e.Hue)
		}
		icons[e.Icon], hues[e.Hue] = name, name
	}
}

func TestResortEmblem_UnknownNameGetsFallback(t *testing.T) {
	if got := resortEmblem("Test Resort"); got != fallbackEmblem {
		t.Errorf("resortEmblem(unknown) = %+v, want fallback %+v", got, fallbackEmblem)
	}
}
