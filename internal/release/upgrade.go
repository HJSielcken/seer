package release

import (
	"strings"

	"github.com/HJSielcken/seer/internal/config"
)

// wanted are the resolutions a title may have, best first.
func wanted(t Target, p config.Profile) []string {
	switch {
	case len(t.Resolutions) > 0:
		return t.Resolutions
	case t.Type == "tv" && len(p.TVResolutions) > 0:
		return p.TVResolutions
	}
	return p.Resolutions
}

// Wanted is the resolution and the source at which files of a title are good
// enough. The source is empty when any will do.
func Wanted(t Target, p config.Profile) (resolution, source string) {
	if list := wanted(t, p); len(list) > 0 {
		resolution = list[0]
	}
	if rank(p.UpgradeUntil, p) > 0 {
		source = p.UpgradeUntil
	}
	return resolution, source
}

// place is the index of a resolution in a list, or -1.
func place(resolutions []string, res string) int {
	for i, r := range resolutions {
		if strings.EqualFold(r, res) {
			return i
		}
	}
	return -1
}

// rank orders sources for upgrades as the score does. Blu-ray and WEB-DL are
// equal, except when files are to be replaced until they are from Blu-ray.
func rank(source string, p config.Profile) int {
	if source == "webdl" && p.UpgradeUntil == "bluray" {
		return sourceScore["bluray"] - 1
	}
	return sourceScore[source]
}

// GoodEnough reports whether a file needs no better release any more: it has
// the first resolution, from the source the profile looks for or a better one,
// or a higher resolution than that.
// A file of which the quality isn't known is left alone too.
func GoodEnough(have Info, t Target, p config.Profile) bool {
	if have.Resolution == "" {
		return true
	}
	list := wanted(t, p)
	at := place(list, have.Resolution)
	if len(list) == 0 || at < 0 && !lower(have.Resolution, list[0]) {
		return true // higher than you want it, on purpose
	}
	if at > 0 && !lower(have.Resolution, list[0]) {
		return true // the first one would be a step down
	}
	return at == 0 && (have.Source == "" || rank(have.Source, p) >= rank(p.UpgradeUntil, p))
}

// Better reports whether a release is clearly better than a file: a resolution
// you like more, or else a better source, or else the repaired version of the
// same release. A lower resolution is never better, whatever the order of the
// list. Once a file is good enough only that last one counts. It never
// holds both ways round, so replacing files comes to an end.
func Better(offer, have Info, t Target, p config.Profile) bool {
	list := wanted(t, p)
	to, from := place(list, offer.Resolution), place(list, have.Resolution)
	if have.Resolution == "" || to < 0 || lower(offer.Resolution, have.Resolution) {
		return false
	}
	if to == from && offer.Source == have.Source && offer.Source != "" && offer.Proper && !have.Proper {
		return offer.Group != "" && offer.Group == have.Group
	}
	if GoodEnough(have, t, p) {
		return false
	}
	switch {
	case from < 0:
		return lower(have.Resolution, offer.Resolution)
	case to != from:
		return to < from
	}
	return offer.Source != "" && have.Source != "" && rank(offer.Source, p) > rank(have.Source, p)
}

// Quality orders releases for an upgrade: resolution first, then source.
func Quality(in Info, t Target, p config.Profile) int {
	list := wanted(t, p)
	at := place(list, in.Resolution)
	if at < 0 {
		return 0
	}
	return (len(list)-at)*1000 + rank(in.Source, p)
}

// lower reports whether resolution a has fewer lines than b.
func lower(a, b string) bool { return place(Resolutions, a) > place(Resolutions, b) }
