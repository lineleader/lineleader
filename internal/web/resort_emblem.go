package web

import "strings"

// emblem is a resort's at-a-glance marker: an icon on a tile tinted with Hue,
// an oklch hue angle. style.css turns the hue into light and dark tints.
type emblem struct {
	Icon string
	Hue  int
}

// fallbackEmblem marks a resort the table doesn't know. Its negative hue
// tells the template to use the neutral tile.
var fallbackEmblem = emblem{Icon: "🏨", Hue: -1}

// resortEmblems is matched in order against the lowercased resort name —
// stored stays and search results carry only names, never resort codes.
//
// The resorts that most often share a results table (BoardWalk, Beach Club,
// Bay Lake Tower, Riviera, Polynesian, Grand Floridian, Animal Kingdom,
// Saratoga) get hues about 45° apart; the rest fill the gaps.
var resortEmblems = []struct {
	match string
	emblem
}{
	{"animal kingdom", emblem{"🦒", 100}},
	{"aulani", emblem{"🌺", 320}},
	{"beach club", emblem{"⛱️", 200}},
	{"bay lake tower", emblem{"🚝", 250}},
	{"boardwalk", emblem{"🎡", 10}},
	{"fort wilderness", emblem{"🏕️", 125}},
	{"old key west", emblem{"🌴", 175}},
	{"grand californian", emblem{"🌲", 160}},
	{"hilton head", emblem{"🎣", 225}},
	{"polynesian", emblem{"🗿", 55}},
	{"riviera", emblem{"🚡", 345}},
	{"saratoga", emblem{"🐎", 145}},
	{"villas at disneyland", emblem{"🏰", 275}},
	{"vero beach", emblem{"🐢", 185}},
	{"grand floridian", emblem{"🎩", 295}},
	{"boulder ridge", emblem{"🐻", 30}},
	{"copper creek", emblem{"🦫", 75}},
}

// resortEmblem returns the emblem for a resort name.
func resortEmblem(name string) emblem {
	lower := strings.ToLower(name)
	for _, r := range resortEmblems {
		if strings.Contains(lower, r.match) {
			return r.emblem
		}
	}
	return fallbackEmblem
}
