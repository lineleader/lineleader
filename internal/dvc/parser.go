package dvc

import (
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ParsePDF extracts and parses a DVC point chart PDF, returning a ResortChart.
// Requires pdftotext to be installed.
func ParsePDF(pdfPath string) (*ResortChart, error) {
	// -fixed keeps header labels horizontally aligned with the data columns
	// they describe; without it pdftotext squeezes some header lines together.
	text, err := extractText(pdfPath, "-layout", "-fixed", "3")
	if err != nil {
		return nil, err
	}
	// It also wraps long titles, so the resort name comes from a plain pass.
	plain, err := extractText(pdfPath, "-layout")
	if err != nil {
		return nil, err
	}
	chart, err := parseLayoutText(text, extractResortCode(filepath.Base(pdfPath)))
	if err != nil {
		return nil, err
	}
	chart.ResortName = resortTitle(strings.Split(plain, "\n"))
	return chart, nil
}

// resortNames maps a chart title to the name the resort is already known by.
// Stays and the web UI identify a resort by name, so it must not change from
// one year's chart to the next.
var resortNames = map[string]string{
	// Titled without the suffix from 2028.
	"Disney's Polynesian Villas & Bungalows": "Disney's Polynesian Villas & Bungalows (including the new Island Tower addition)",
}

// resortTitle returns the resort name from the first non-blank line.
func resortTitle(lines []string) string {
	for _, l := range lines {
		if fields := strings.Fields(l); len(fields) > 0 {
			title := strings.Join(fields, " ")
			if name, ok := resortNames[title]; ok {
				return name
			}
			return title
		}
	}
	return ""
}

// extractText runs pdftotext with args on pdfPath and returns its stdout.
// Callers must tolerate runs of spaces between words.
func extractText(pdfPath string, args ...string) (string, error) {
	out, err := exec.Command("pdftotext", append(args, pdfPath, "-")...).Output()
	if err != nil {
		return "", fmt.Errorf("pdftotext: %w", err)
	}
	return string(out), nil
}

// extractResortCode derives a short resort code from a filename.
// e.g. "VGF-2026.pdf" → "VGF", "2027_VGF.pdf" → "VGF"
func extractResortCode(filename string) string {
	name := strings.TrimSuffix(filename, filepath.Ext(filename))
	parts := regexp.MustCompile(`[-_]`).Split(name, -1)
	for _, p := range parts {
		if regexp.MustCompile(`^[A-Z]{2,5}$`).MatchString(p) {
			return p
		}
	}
	return name
}

// parseInts extracts all integer values from s in left-to-right order.
func parseInts(s string) []int {
	var result []int
	for _, tok := range regexp.MustCompile(`\d+`).FindAllString(s, -1) {
		n, _ := strconv.Atoi(tok)
		result = append(result, n)
	}
	return result
}

// parseIntsAfterKeyword extracts integers from s that appear AFTER the first
// occurrence of keyword. This prevents date numbers on the same line (e.g.,
// "Jan 1 - Jan 31  FRI—SAT  20  24...") from contaminating point values.
func parseIntsAfterKeyword(s, keyword string) []int {
	idx := strings.Index(strings.ToUpper(s), strings.ToUpper(keyword))
	if idx < 0 {
		return parseInts(s)
	}
	return parseInts(s[idx+len(keyword):])
}

// runeCenter returns the horizontal center, in characters, of line[start:end].
// Characters rather than bytes: data rows contain multi-byte dashes (SUN—THU).
func runeCenter(line string, start, end int) int {
	return utf8.RuneCountInString(line[:start]) + utf8.RuneCountInString(line[start:end])/2
}

// parseIntCentersAfterKeyword is the positional variant of parseIntsAfterKeyword:
// it returns the horizontal center of each integer.
func parseIntCentersAfterKeyword(s, keyword string) []int {
	offset := 0
	if idx := strings.Index(strings.ToUpper(s), strings.ToUpper(keyword)); idx >= 0 {
		offset = idx + len(keyword)
	}
	var out []int
	for _, m := range regexp.MustCompile(`\d+`).FindAllStringIndex(s[offset:], -1) {
		out = append(out, runeCenter(s, offset+m[0], offset+m[1]))
	}
	return out
}

// knownRoomTypes lists DVC room types with distinguishing keywords and metadata.
// Longer/more-specific keywords must appear before shorter ones to avoid substring matches.
var knownRoomTypes = []struct {
	keyword string
	name    string
	sleeps  int
}{
	{"THREE-BEDROOM TREEHOUSE", "THREE-BEDROOM TREEHOUSE VILLA", 9},
	{"THREE-BEDROOM BEACH COTTAGE", "THREE-BEDROOM BEACH COTTAGE", 12},
	{"THREE-BEDROOM", "THREE-BEDROOM GRAND VILLA", 12},
	{"TWO-BEDROOM BEACH COTTAGE", "TWO-BEDROOM BEACH COTTAGE", 12},
	{"TWO-BEDROOM CABIN", "TWO-BEDROOM CABIN", 8},
	{"TWO-BEDROOM BUNGALOW", "TWO-BEDROOM BUNGALOW", 8},
	{"TWO-BEDROOM PENTHOUSE", "PENTHOUSE TWO-BEDROOM VILLA", 8},
	{"TWO-BEDROOM", "TWO-BEDROOM VILLA", 9},
	{"ONE-BEDROOM", "ONE-BEDROOM VILLA", 5},
	{"DELUXE INN ROOM", "DELUXE INN ROOM", 4},
	{"GARDEN ROOM DELUXE STUDIO", "GARDEN ROOM DELUXE STUDIO", 4},
	{"GARDEN ROOM DUO STUDIO", "GARDEN ROOM DUO STUDIO", 2},
	{"DELUXE STUDIO", "DELUXE STUDIO", 5},
	{"TOWER STUDIO", "TOWER STUDIO", 2},
	{"RESORT STUDIO", "RESORT STUDIO", 5},
	{"DUO STUDIO", "DUO STUDIO", 2},
	{"HOTEL ROOM", "HOTEL ROOM", 4},
	{"CABIN", "CABIN", 6},
}

// dateRangeRE matches "Month D - Month D" and single-day "Month D" travel
// periods. The space before the day is optional ("Apr16").
var dateRangeRE = regexp.MustCompile(
	`(?i)\b(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sept|Sep|Oct|Nov|Dec)\b\s*(\d{1,2})\b(?:\s*-\s*(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sept|Sep|Oct|Nov|Dec)\s*(\d{1,2})\b)?`,
)

var monthMap = map[string]time.Month{
	"jan": time.January, "feb": time.February, "mar": time.March,
	"apr": time.April, "may": time.May, "jun": time.June,
	"jul": time.July, "aug": time.August, "sep": time.September,
	"sept": time.September, "oct": time.October, "nov": time.November,
	"dec": time.December,
}

func parseMonth(s string) time.Month { return monthMap[strings.ToLower(s)] }

func parseDateRangesFromLine(line string, year int) []DateRange {
	matches := dateRangeRE.FindAllStringSubmatch(line, -1)
	var result []DateRange
	for _, m := range matches {
		start := time.Date(year, parseMonth(m[1]), mustAtoi(m[2]), 0, 0, 0, 0, time.UTC)
		end := start
		if m[3] != "" {
			end = time.Date(year, parseMonth(m[3]), mustAtoi(m[4]), 0, 0, 0, 0, time.UTC)
		}
		result = append(result, DateRange{
			Start: start.Format("2006-01-02"),
			End:   end.Format("2006-01-02"),
		})
	}
	return result
}

func mustAtoi(s string) int { n, _ := strconv.Atoi(s); return n }

// viewCodeRE matches isolated DVC view codes. TP/SV/PM must appear before single-letter
// alternatives to prevent partial matches. B/P uses a literal slash (no word boundary needed).
var viewCodeRE = regexp.MustCompile(`\b(TP|SV|PM|R|P|S|V|C|I|O)\b|B/P`)

// legendCodeRE matches a line that starts with a view code definition: "CODE - description"
var legendCodeRE = regexp.MustCompile(`^\s*[A-Z]{1,3}(?:/[A-Z]{1,2})?\s*-\s*\S`)

// namedViewRE matches a view spelled out above its column instead of coded
// (Vero Beach). It is case-sensitive: column headers are uppercase, legends
// ("S - Standard View") are not.
var namedViewRE = regexp.MustCompile(`\b(STANDARD|OCEAN)\s+VIEW\b`)

// namedViews gives spelled-out views the codes other charts' legends define.
var namedViews = map[string]string{"STANDARD": "S", "OCEAN": "O"}

// sleepsRE captures N in "(Sleeps up to N)" and in Animal Kingdom's
// "(All sleep up to 4, most sleep up to 5)".
var sleepsRE = regexp.MustCompile(`(?i)sleeps?\s+up\s+to\s+(\d+)\s*\)`)

// qualifierRE matches header words that turn a base room type on the NIGHTS
// line into a more specific variant.
var qualifierRE = regexp.MustCompile(`(?i)\b(BUNGALOW|PENTHOUSE|CABIN|BEACH\s+COTTAGE|TREEHOUSE|tower\s+inventory)\b`)

// gardenPrefix is a group heading that spans several room types, which are
// named on a lower header line.
const gardenPrefix = "GARDEN ROOM"

// label is a piece of header text and its horizontal center in characters.
type label struct {
	name   string
	sleeps int
	x      int
}

// phraseRE compiles a case-insensitive pattern for phrase that allows any amount
// of space between its words.
func phraseRE(phrase string) *regexp.Regexp {
	words := strings.Fields(phrase)
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(?i)` + strings.Join(words, `\s+`))
}

// matchRoomType returns the first known room type (longest keywords first)
// whose keyword appears in text.
func matchRoomType(text string) (name string, sleeps int, found bool) {
	upper := strings.ToUpper(strings.Join(strings.Fields(text), " "))
	for _, rt := range knownRoomTypes {
		if strings.Contains(upper, rt.keyword) {
			return rt.name, rt.sleeps, true
		}
	}
	return "", 0, false
}

// findRoomLabels returns every known room type named on line, left to right.
func findRoomLabels(line string) []label {
	var out []label
	taken := make([]bool, len(line))
	for _, rt := range knownRoomTypes {
		for _, m := range phraseRE(rt.keyword).FindAllStringIndex(line, -1) {
			if taken[m[0]] || taken[m[1]-1] {
				continue
			}
			for i := m[0]; i < m[1]; i++ {
				taken[i] = true
			}
			out = append(out, label{name: rt.name, sleeps: rt.sleeps, x: runeCenter(line, m[0], m[1])})
		}
	}
	slices.SortFunc(out, func(a, b label) int { return a.x - b.x })
	return out
}

// roomLabels returns one label per column group, left to right.
func roomLabels(headerLines []string, nightsIdx int) []label {
	nights := headerLines[nightsIdx]
	labels := findRoomLabels(nights)
	m := phraseRE(gardenPrefix).FindStringIndex(nights)
	if m == nil {
		return labels
	}
	// Expand the prefix into the room types listed beneath it, i.e. those
	// right of the midpoint between the prefix and the preceding group.
	left := 0
	if len(labels) > 0 {
		left = (labels[len(labels)-1].x + runeCenter(nights, m[0], m[1])) / 2
	}
	var subs []label
	for _, line := range headerLines[nightsIdx+1:] {
		for _, sub := range findRoomLabels(line) {
			if sub.x <= left {
				continue
			}
			if name, sleeps, ok := matchRoomType(gardenPrefix + " " + sub.name); ok {
				sub.name, sub.sleeps = name, sleeps
			}
			subs = append(subs, sub)
		}
	}
	slices.SortFunc(subs, func(a, b label) int { return a.x - b.x })
	return append(labels, subs...)
}

// applySleeps takes occupancy from the "(Sleeps up to N)" annotations. When
// there is exactly one per group, they are also better-centered anchors than
// the NIGHTS labels.
func applySleeps(labels []label, headerLines []string) {
	var notes []label
	for _, line := range headerLines {
		for _, m := range sleepsRE.FindAllStringSubmatchIndex(line, -1) {
			// Center on the whole parenthesised note, not just the matched tail.
			start := strings.LastIndex(line[:m[0]], "(")
			if start < 0 {
				start = m[0]
			}
			n := mustAtoi(line[m[2]:m[3]])
			notes = append(notes, label{sleeps: n, x: runeCenter(line, start, m[1])})
		}
	}
	slices.SortFunc(notes, func(a, b label) int { return a.x - b.x })
	if len(notes) == len(labels) {
		for i := range labels {
			labels[i].x, labels[i].sleeps = notes[i].x, notes[i].sleeps
		}
		return
	}
	for _, n := range notes {
		labels[nearest(labels, n.x, func(l label) int { return l.x })].sleeps = n.sleeps
	}
}

// applyQualifiers renames groups that have a variant word under their label.
func applyQualifiers(labels []label, headerLines []string) {
	tower := make([]bool, len(labels))
	for _, line := range headerLines {
		for _, m := range qualifierRE.FindAllStringIndex(line, -1) {
			word := strings.ToUpper(strings.Join(strings.Fields(line[m[0]:m[1]]), " "))
			i := nearest(labels, runeCenter(line, m[0], m[1]), func(l label) int { return l.x })
			if word == "TOWER INVENTORY" {
				tower[i] = true
				continue
			}
			base := strings.TrimSuffix(strings.TrimSuffix(labels[i].name, " GRAND VILLA"), " VILLA")
			if name, _, ok := matchRoomType(base + " " + word); ok {
				labels[i].name = name
			}
		}
	}
	for i := range labels {
		if tower[i] {
			labels[i].name = "TOWER " + labels[i].name
		}
	}
}

// nearest returns the index of the item whose position is closest to x.
func nearest[T any](items []T, x int, pos func(T) int) int {
	best := 0
	for i := range items {
		if absInt(pos(items[i])-x) < absInt(pos(items[best])-x) {
			best = i
		}
	}
	return best
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// columnViews assigns each view in the header, coded or spelled out, to the data
// column beneath it. Columns without one get "".
func columnViews(headerLines []string, dataCols []int) []string {
	codeLine := ""
	best := 1
	for _, line := range headerLines {
		if n := len(viewCodeRE.FindAllString(line, -1)); n > best {
			best, codeLine = n, line
		}
	}
	legendEnd := 0
	if m := legendCodeRE.FindStringIndex(codeLine); m != nil {
		legendEnd = m[1]
	}
	views := make([]string, len(dataCols))
	for _, m := range viewCodeRE.FindAllStringIndex(codeLine, -1) {
		if m[0] < legendEnd {
			continue
		}
		i := nearest(dataCols, runeCenter(codeLine, m[0], m[1]), func(x int) int { return x })
		views[i] = codeLine[m[0]:m[1]]
	}
	for _, line := range headerLines {
		for _, m := range namedViewRE.FindAllStringSubmatchIndex(line, -1) {
			i := nearest(dataCols, runeCenter(line, m[0], m[1]), func(x int) int { return x })
			views[i] = namedViews[line[m[2]:m[3]]]
		}
	}
	return views
}

// validGroup reports whether columns with these views can share a room type:
// either a lone column, or columns that all have distinct view codes. A run of
// columns with no views at all never occurs.
func validGroup(views []string) bool {
	if len(views) == 1 {
		return true
	}
	seen := map[string]bool{}
	for _, v := range views {
		if v == "" || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// groupColumns splits the data columns into one contiguous run per label,
// choosing the split whose run centers lie closest to the label centers.
// It returns the column count of each group.
func groupColumns(labels []label, dataCols []int, views []string) ([]int, error) {
	n, m := len(dataCols), len(labels)
	cost := make([][]float64, m+1) // cost[g][c]: first g groups cover first c columns
	from := make([][]int, m+1)
	for g := range cost {
		cost[g] = make([]float64, n+1)
		from[g] = make([]int, n+1)
		for c := range cost[g] {
			cost[g][c] = math.Inf(1)
		}
	}
	cost[0][0] = 0
	for g := 1; g <= m; g++ {
		for end := g; end <= n; end++ {
			sum := 0
			for start := end - 1; start >= g-1; start-- {
				sum += dataCols[start]
				if !validGroup(views[start:end]) {
					continue
				}
				d := float64(sum)/float64(end-start) - float64(labels[g-1].x)
				if c := cost[g-1][start] + d*d; c < cost[g][end] {
					cost[g][end], from[g][end] = c, start
				}
			}
		}
	}
	if math.IsInf(cost[m][n], 1) {
		return nil, fmt.Errorf("cannot split %d data columns into %d room types", n, m)
	}
	sizes := make([]int, m)
	for g, end := m, n; g > 0; g-- {
		sizes[g-1] = end - from[g][end]
		end = from[g][end]
	}
	return sizes, nil
}

// parseColumns extracts []Column anchored on the first data row's integer
// positions. The data row defines the column count; the header lines above it
// (the block preceding TRAVEL PERIODS) supply each column's room type, view,
// and sleeps.
func parseColumns(headerLines []string, firstDataLine string) ([]Column, error) {
	keyword := "THU"
	if !strings.Contains(strings.ToUpper(firstDataLine), "THU") {
		keyword = "SAT"
	}
	dataCols := parseIntCentersAfterKeyword(firstDataLine, keyword)
	if len(dataCols) == 0 {
		return nil, fmt.Errorf("no integer columns in data row")
	}

	nightsIdx := slices.IndexFunc(headerLines, func(l string) bool {
		return strings.Contains(strings.ToUpper(l), "NIGHTS")
	})
	if nightsIdx < 0 {
		return nil, fmt.Errorf("could not find NIGHTS header line")
	}
	labels := roomLabels(headerLines, nightsIdx)
	if len(labels) == 0 {
		return nil, fmt.Errorf("no column groups on NIGHTS line")
	}
	applySleeps(labels, headerLines[nightsIdx+1:])
	applyQualifiers(labels, headerLines[nightsIdx+1:])

	views := columnViews(headerLines, dataCols)
	sizes, err := groupColumns(labels, dataCols, views)
	if err != nil {
		return nil, err
	}
	var columns []Column
	for g, size := range sizes {
		for range size {
			columns = append(columns, Column{
				RoomType: labels[g].name,
				View:     views[len(columns)],
				Sleeps:   labels[g].sleeps,
			})
		}
	}
	return columns, nil
}

type pendingSeason struct {
	dates  []DateRange
	sunThu []int
	friSat []int
}

func (p *pendingSeason) complete() bool {
	return len(p.sunThu) > 0 && len(p.friSat) > 0 && len(p.dates) > 0
}

func (p *pendingSeason) toSeason() Season {
	return Season{Periods: p.dates, SunThu: p.sunThu, FriSat: p.friSat}
}

func (p *pendingSeason) reset() {
	p.dates = nil
	p.sunThu = nil
	p.friSat = nil
}

var travelPeriodsRE = regexp.MustCompile(`TRAVEL\s+PERIODS`)

// parseLayoutText parses the pdftotext -layout output into a ResortChart.
func parseLayoutText(text string, resortCode string) (*ResortChart, error) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return nil, fmt.Errorf("empty PDF text")
	}

	year := 0
	yearRE := regexp.MustCompile(`(\d{4})\s+VACATION\s+POINTS\s+PER\s+NIGHT`)
	for _, l := range lines {
		if m := yearRE.FindStringSubmatch(l); m != nil {
			year, _ = strconv.Atoi(m[1])
			break
		}
	}
	if year == 0 {
		return nil, fmt.Errorf("could not find year in PDF text")
	}

	// Split at "TRAVEL PERIODS" (or first SUN—THU line as fallback).
	splitIdx := -1
	firstSunThuIdx := -1
	for i, l := range lines {
		if travelPeriodsRE.MatchString(l) && splitIdx < 0 {
			splitIdx = i
		}
		if firstSunThuIdx < 0 && strings.Contains(l, "SUN") && strings.Contains(l, "THU") {
			firstSunThuIdx = i
		}
	}
	if splitIdx < 0 {
		splitIdx = firstSunThuIdx
	}
	if splitIdx < 0 {
		return nil, fmt.Errorf("could not find data section start")
	}

	// Locate the first data row (SUN—THU or SUN—SAT) to anchor column positions.
	firstDataLine := ""
	for _, l := range lines[splitIdx:] {
		upper := strings.ToUpper(l)
		if strings.Contains(upper, "SUN") && (strings.Contains(upper, "THU") || strings.Contains(upper, "SAT")) {
			firstDataLine = l
			break
		}
	}
	if firstDataLine == "" {
		return nil, fmt.Errorf("could not find first data row")
	}

	columns, err := parseColumns(lines[:splitIdx], firstDataLine)
	if err != nil {
		return nil, fmt.Errorf("parsing columns: %w", err)
	}

	seasons, err := parseSeasons(lines[splitIdx:], year)
	if err != nil {
		return nil, fmt.Errorf("parsing seasons: %w", err)
	}

	return &ResortChart{
		ResortName: resortTitle(lines),
		ResortCode: resortCode,
		Year:       year,
		Columns:    columns,
		Seasons:    seasons,
	}, nil
}

// parseSeasons extracts all seasons from the data section of the layout text.
func parseSeasons(dataLines []string, year int) ([]Season, error) {
	var seasons []Season
	var pending pendingSeason
	// The WEEKLY row is the last rate row of a block, but travel periods can
	// continue below it; the block ends at the next blank line.
	sawWeekly := false

	flush := func() {
		sawWeekly = false
		if pending.complete() {
			seasons = append(seasons, pending.toSeason())
		}
		pending.reset()
	}

	for _, line := range dataLines {
		upper := strings.ToUpper(line)
		isSunThu := strings.Contains(upper, "SUN") && strings.Contains(upper, "THU")
		isFriSat := strings.Contains(upper, "FRI") && strings.Contains(upper, "SAT")
		// SUN—SAT: uniform nightly rate (e.g. AULANI) — same value for both Sun-Thu and Fri-Sat.
		isSunSat := strings.Contains(upper, "SUN") && strings.Contains(upper, "SAT") &&
			!strings.Contains(upper, "THU") && !strings.Contains(upper, "FRI")
		isWeekly := strings.Contains(upper, "WEEKLY")

		dates := parseDateRangesFromLine(line, year)

		if sawWeekly && strings.TrimSpace(line) == "" {
			flush()
			continue
		}

		switch {
		case isSunThu:
			flush()
			pending.sunThu = parseIntsAfterKeyword(line, "THU")
			pending.dates = append(pending.dates, dates...)
		case isSunSat:
			flush()
			vals := parseIntsAfterKeyword(line, "SAT")
			pending.sunThu = vals
			pending.friSat = vals
			pending.dates = append(pending.dates, dates...)
		case isFriSat:
			pending.friSat = parseIntsAfterKeyword(line, "SAT")
			pending.dates = append(pending.dates, dates...)
		case isWeekly:
			pending.dates = append(pending.dates, dates...)
			sawWeekly = true
		case len(dates) > 0:
			pending.dates = append(pending.dates, dates...)
		}
	}
	flush()

	return seasons, nil
}
