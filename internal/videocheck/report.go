package videocheck

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
)

// Report is what a check found, or has found so far.
type Report struct {
	Checked  string `json:"checked"` // "0:32:00 to 0:34:00"
	Duration string `json:"duration,omitempty"`
	// Decoded is false when the file was only read.
	Decoded  bool      `json:"decoded"`
	Pictures int       `json:"picturesDecoded,omitempty"`
	Sound    int       `json:"soundTracks"`
	Problems []Problem `json:"problems"`
	Total    int       `json:"totalProblems"`
	BitRate  *BitRate  `json:"bitRate,omitempty"`
}

// Problem is a place where something is wrong.
type Problem struct {
	From string `json:"from"` // "0:32:50", about right to a second or two
	To   string `json:"to"`
	Kind string `json:"kind"`
	What string `json:"what"`
	// Errors counts what ffmpeg said there, and Says has the first of it.
	Errors int      `json:"errors,omitempty"`
	Says   []string `json:"ffmpegSays,omitempty"`
}

// BitRate is of picture and sound together. A peak can be too much for a TV or
// the network, while nothing is wrong with the file.
type BitRate struct {
	Average float64 `json:"averageMbps"`
	Peak    float64 `json:"peakMbps"` // over 10 seconds
	PeakAt  string  `json:"peakAt"`
}

const (
	kindDamage = "damage"     // ffmpeg can't read or decode what is there
	kindHole   = "hole"       // there is nothing for a while
	kindEnds   = "ends early" // it stops before the end
	kindTime   = "time"
	kindFormat = "format"
	kindOpen   = "unreadable" // the file can't be opened at all
)

type problem struct {
	from, to float64
	kind     string
	text     string
}

type span struct{ at, long float64 }

type times []span

func (t *times) add(at, long float64) { *t = append(*t, span{at, long}) }

// holes are where nothing is shown for half a second or more, and end is
// where the last one stops.
func (t times) holes() (out []span, end float64) {
	sorted := slices.Clone(t)
	slices.SortFunc(sorted, func(a, b span) int { return cmp.Compare(a.at, b.at) })
	for i, s := range sorted {
		if i > 0 && s.at-end >= 0.5 {
			out = append(out, span{end, s.at - end})
		}
		end = max(end, s.at+s.long)
	}
	return out, end
}

const (
	together = 5  // seconds between errors that are one problem
	maxShown = 40 // problems in a report
	maxSaid  = 5  // different messages for each
)

// Report tells what the check found. It can be asked while it runs.
func (c *Check) Report() Report {
	c.mu.Lock()
	defer c.mu.Unlock()
	until := c.opts.To
	if c.duration > 0 && (until == 0 || until > c.duration) {
		until = c.duration
	}
	r := Report{Decoded: !c.opts.Quick, Problems: []Problem{}, Checked: Clock(c.opts.From) + " to " + Clock(until)}
	if c.duration > 0 {
		r.Duration = Clock(c.duration)
	}
	if until == 0 {
		r.Checked = "from " + Clock(c.opts.From)
	}
	// Only the part that was asked for.
	inside := func(from, to float64) bool { return to >= c.opts.From && (until == 0 || from <= until) }
	for _, s := range c.shown {
		if inside(s.at, s.at) {
			r.Pictures++
		}
	}

	var found []problem
	picture, packets := false, 0
	for i, s := range c.streams {
		packets += len(s.times)
		list, name, late := s.times, c.name(i), 60.0
		if s.kind == "video" {
			picture, late = true, 10
			if !c.opts.Quick {
				list = c.shown
			}
		} else {
			r.Sound++
		}
		holes, end := list.holes()
		for _, h := range holes {
			if inside(h.at, h.at+h.long) {
				found = append(found, problem{h.at, h.at + h.long, kindHole, fmt.Sprintf("%s is gone for %.1f seconds", name, h.long)})
			}
		}
		if c.done && until > 0 && end < until-min(late, max((until-c.opts.From)/2, 1)) {
			found = append(found, problem{max(end, c.opts.From), until, kindEnds, fmt.Sprintf("%s stops at %s, and should go on until %s", name, Clock(end), Clock(until))})
		}
	}
	switch {
	case c.done && c.duration > 0 && c.opts.From >= c.duration:
		found = []problem{{c.opts.From, c.opts.From, kindOpen, "there is nothing here: the file says it is " + Clock(c.duration) + " long"}}
		packets = 0
	case c.done && packets == 0:
		what := "nothing in this file or part can be read"
		if c.last != "" {
			what += ": " + c.last
		}
		found = []problem{{c.opts.From, until, kindOpen, what}}
	case c.done && !picture:
		found = append(found, problem{c.opts.From, until, kindOpen, "there is no picture in this file"})
	case c.done && c.failed:
		at := c.now()
		found = append(found, problem{at, at, kindDamage, "ffmpeg gave up here: " + c.last})
	}
	for _, p := range c.other {
		if inside(p.from, p.to) {
			found = append(found, p)
		}
	}
	for _, p := range found {
		r.Problems = append(r.Problems, Problem{From: Clock(p.from), To: Clock(p.to), Kind: p.kind, What: p.text})
	}
	starts := make([]float64, len(found))
	for i, p := range found {
		starts[i] = p.from
	}
	if packets > 0 || !c.done {
		for _, g := range c.damage(inside) {
			r.Problems, starts = append(r.Problems, g.Problem), append(starts, g.at)
		}
	}
	order := make([]int, len(starts))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(starts[a], starts[b]) })
	sorted := []Problem{}
	for _, i := range order {
		sorted = append(sorted, r.Problems[i])
	}
	r.Total, r.Problems = len(sorted), sorted[:min(len(sorted), maxShown)]
	r.BitRate = c.bitRate(until)
	return r
}

type damaged struct {
	Problem
	at float64
}

var reNumbers = regexp.MustCompile(`\d+`)

// damage puts the errors of about the same time together.
func (c *Check) damage(inside func(from, to float64) bool) []damaged {
	var out []damaged
	seen, last := map[string]bool{}, math.Inf(-1)
	for _, e := range c.errs { // in the order they came
		// About the pictures that were only read to get going.
		if !inside(e.from, e.to) && (c.opts.Quick || len(c.shown) > 0 || !c.done) {
			continue
		}
		if len(out) == 0 || math.Abs(e.from-last) > together {
			out = append(out, damaged{Problem{From: Clock(e.from), Kind: kindDamage, What: "ffmpeg can't read or decode this well"}, e.from})
			clear(seen)
		}
		last = e.from
		g := &out[len(out)-1]
		g.To = Clock(e.to)
		g.Errors++
		// The same message with other numbers says nothing new.
		if key := reNumbers.ReplaceAllString(e.text, "0"); !seen[key] && len(g.Says) < maxSaid {
			seen[key], g.Says = true, append(g.Says, e.text)
		}
	}
	return out
}

func (c *Check) bitRate(until float64) *BitRate {
	perSecond, all, first, end := map[int]int64{}, int64(0), math.MaxInt, 0
	for _, s := range c.streams {
		for at, n := range s.bytes {
			if float64(at) < math.Floor(c.opts.From) || until > 0 && float64(at) > until {
				continue
			}
			perSecond[at] += n
			all, first, end = all+n, min(first, at), max(end, at)
		}
	}
	if len(perSecond) < 10 {
		return nil
	}
	mbps := func(bytes int64, seconds int) float64 {
		return math.Round(float64(bytes)*8/float64(seconds)/1e5) / 10
	}
	window, best, at := int64(0), int64(0), first
	for t := first; t <= end; t++ {
		window += perSecond[t] - perSecond[t-10]
		if window > best {
			best, at = window, max(t-9, first)
		}
	}
	average := mbps(all, end-first+1)
	return &BitRate{Average: average, Peak: max(mbps(best, 10), average), PeakAt: Clock(float64(at))}
}

// Progress is how far the check is, from 0 to 1.
func (c *Check) Progress() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return 1
	}
	from, until := max(c.opts.From-lead, 0), c.opts.To
	if c.duration > 0 && (until == 0 || until > c.duration) {
		until = c.duration
	}
	if until <= from {
		return 0
	}
	return math.Round(min(max((c.now()-from)/(until-from), 0), 0.99)*100) / 100
}
