// Package datetime turns Vietnamese and English date and time phrases into
// ISO 8601 values. It is rules only: the same request always gives the same answer.
//
// The input is tokenized, scanned into items such as a clock time or a weekday,
// and the items are resolved against the reference time. Word order is free.
package datetime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
)

const (
	version       = "1"
	maxRangeTries = 8
)

// Result mirrors DatetimeResult in api/openapi.yaml.
type Result struct {
	Type        string `json:"type"`
	Start       string `json:"start,omitempty"`
	End         string `json:"end,omitempty"`
	Duration    string `json:"duration,omitempty"`
	Granularity string `json:"granularity,omitempty"`
	Timezone    string `json:"timezone"`
	Language    string `json:"language,omitempty"`
}

type options struct {
	Prefer    string `json:"prefer"`
	WeekStart string `json:"week_start"`
	Version   string `json:"version"`
}

type Normalizer struct{}

func New() *Normalizer { return &Normalizer{} }

func (*Normalizer) Descriptor() normalize.Descriptor { return descriptor }

func parseOptions(raw json.RawMessage) (options, error) {
	o := options{Prefer: "future", WeekStart: "monday", Version: version}
	if len(raw) == 0 || string(raw) == "null" {
		return o, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o); err != nil {
		return o, &normalize.OptionsError{Detail: "options may only contain the strings prefer, week_start and version."}
	}
	switch {
	case o.Prefer != "future" && o.Prefer != "past" && o.Prefer != "nearest":
		return o, &normalize.OptionsError{Detail: "options.prefer must be future, past or nearest."}
	case o.WeekStart != "monday" && o.WeekStart != "sunday":
		return o, &normalize.OptionsError{Detail: "options.week_start must be monday or sunday."}
	case o.Version != version:
		return o, &normalize.OptionsError{Detail: fmt.Sprintf("options.version must be %q.", version)}
	}
	return o, nil
}

func dayFirst(c normalize.Context) bool {
	if c.Country != "" {
		return c.Country != "US"
	}
	return len(c.Locales) == 0 || c.Locales[0] != en
}

func (*Normalizer) Normalize(_ context.Context, req normalize.Request) (normalize.Outcome, error) {
	opts, err := parseOptions(req.Options)
	if err != nil {
		return normalize.Outcome{}, err
	}
	s := &scanner{toks: tokenize(req.Input), dayFirst: dayFirst(req.Context), orderKnown: req.Context.Country != ""}
	for _, l := range req.Context.Locales {
		s.vi = s.vi || l == vi
		s.en = s.en || l == en
	}
	if !s.vi && !s.en {
		s.vi, s.en = true, true
	}
	r := &resolver{now: req.Context.Reference.In(req.Context.Location), loc: req.Context.Location, opts: opts}

	items := s.scan()
	var warnings []string
	var usable []item
	recurring := false
	for _, it := range items {
		switch it.kind {
		case kLunar:
			return unparsed("Lunar calendar dates aren't supported yet."), nil
		case kBadDate:
			return unparsed("That day does not exist in the calendar."), nil
		case kRecurring:
			recurring = true
		default:
			usable = append(usable, it)
		}
	}
	out := r.resolve(usable)
	if recurring {
		warnings = append(warnings, "Recurring times aren't supported yet. Only one occurrence is returned.")
	}
	warnings = append(warnings, out.warnings...)

	used := usedTokens(s.toks, items, out.unused)
	complete := true
	for i, t := range s.toks {
		complete = complete && (used[i] || t.symbol())
	}
	if loneWeak(usable) && !complete {
		out.readings = nil // "2026" in the middle of other text is just a number
	}
	if len(out.readings) == 0 {
		if recurring {
			return unparsed("Recurring times aren't supported yet."), nil
		}
		return unparsed(out.warnings...), nil
	}

	res := normalize.Outcome{Status: normalize.StatusOK, Warnings: warnings, Spans: spans(req.Input, s.toks, used)}
	scale := 1.0
	if !complete {
		res.Status = normalize.StatusPartial
		scale = 0.8
	}
	lang := language(usable, req.Context.Locales)
	seen := map[Result]bool{}
	for _, rd := range out.readings {
		rd.result.Timezone, rd.result.Language = req.Context.Location.String(), lang
		if seen[rd.result] {
			continue
		}
		seen[rd.result] = true
		if err := rd.result.validate(); err != nil {
			if len(seen) == 1 {
				return unparsed("The date is out of range."), nil
			}
			continue
		}
		conf := math.Round(rd.confidence*scale*100) / 100
		if len(seen) == 1 {
			res.Result, res.Confidence = rd.result, conf
		} else {
			res.Alternatives = append(res.Alternatives, normalize.Alternative{Result: rd.result, Confidence: conf})
		}
	}
	return res, nil
}

// resolve splits the items at a range word if that gives a sensible range,
// and otherwise reads them as one point or period.
func (r *resolver) resolve(items []item) resolved {
	var rest []item
	opened := false
	tries := 0
	for i, it := range items {
		if it.kind != kConnector {
			if it.kind != kFiller {
				rest = append(rest, it)
			}
			continue
		}
		if it.conn == rangeStart {
			opened = true
			if i > 0 && it.lang == en && items[i-1].kind == kDuration {
				if out, ok := r.offsetFrom(items[i-1].span, withoutConnectors(items[i+1:])); ok {
					return out
				}
			}
			continue
		}
		if it.conn == rangeAnd && !opened {
			continue
		}
		// Each try reads every item again, so a long run of dashes must not mean a long run of tries.
		if tries++; tries > maxRangeTries {
			continue
		}
		if out, ok := r.between(withoutConnectors(items[:i]), withoutConnectors(items[i+1:])); ok {
			return out
		}
	}
	return r.single(collect(rest))
}

func withoutConnectors(items []item) (out []item) {
	for _, it := range items {
		if it.kind != kConnector && it.kind != kFiller {
			out = append(out, it)
		}
	}
	return out
}

func loneWeak(items []item) bool {
	n, weak := 0, false
	for _, it := range items {
		if it.kind == kFiller || it.kind == kConnector || it.kind == kNumber {
			continue
		}
		n++
		weak = it.kind == kPeriod && it.weak
	}
	return n == 1 && weak
}

// usedTokens marks tokens that contributed to the result. Small words such as
// "at" or "từ" count when they touch something that did.
func usedTokens(toks []token, items, unused []item) []bool {
	dropped := map[int]bool{}
	for _, it := range unused {
		dropped[it.from] = true
	}
	used := make([]bool, len(toks))
	glue := make([]bool, len(toks))
	for _, it := range items {
		for i := it.from; i < it.to; i++ {
			switch it.kind {
			case kFiller, kConnector:
				glue[i] = true
			case kRecurring:
			default:
				used[i] = !dropped[it.from]
			}
		}
	}
	for i := 1; i < len(toks); i++ {
		used[i] = used[i] || (glue[i] && used[i-1])
	}
	for i := len(toks) - 2; i >= 0; i-- {
		used[i] = used[i] || (glue[i] && used[i+1])
	}
	return used
}

func spans(input string, toks []token, used []bool) []normalize.Span {
	runes := []rune(input)
	var out []normalize.Span
	for i := 0; i < len(toks); {
		if !used[i] {
			i++
			continue
		}
		j := i
		for j < len(toks) && used[j] {
			j++
		}
		a, b := i, j-1
		for a < b && strings.Contains(",;.()!?:|\"'-", toks[a].text) {
			a++
		}
		for b > a && strings.Contains(",;(!?:|\"'-", toks[b].text) {
			b--
		}
		// Keep the last dot of "p.m." but not a full stop.
		if b > a && toks[b].text == "." && toks[b-1].text != "m" {
			b--
		}
		start, end := toks[a].start, toks[b].end
		out = append(out, normalize.Span{Start: start, End: end, Text: string(runes[start:end])})
		i = j
	}
	return out
}

// language is the one most items were written in. Digits alone have none, so the
// caller's only locale is used if there is exactly one.
func language(items []item, locales []string) string {
	n := map[string]int{}
	for _, it := range items {
		if it.kind != kNumber {
			n[it.lang]++
		}
	}
	switch {
	case n[vi] > n[en]:
		return vi
	case n[en] > n[vi]:
		return en
	case n[vi] > 0 && len(locales) > 0:
		return locales[0]
	case len(locales) == 1:
		return locales[0]
	}
	return ""
}

func unparsed(warnings ...string) normalize.Outcome {
	return normalize.Outcome{Status: normalize.StatusUnparsed, Warnings: warnings}
}

// validate is the last check against the published result schema.
func (r Result) validate() error {
	parse := func(s string) (time.Time, error) {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t, err = time.Parse(time.DateOnly, s)
		}
		if err == nil && (t.Year() < 1 || t.Year() > 9999) {
			err = fmt.Errorf("year out of range")
		}
		return t, err
	}
	switch r.Type {
	case "duration":
		if len(r.Duration) < 3 || r.Duration[0] != 'P' {
			return fmt.Errorf("bad duration %q", r.Duration)
		}
		return nil
	case "instant", "date":
		_, err := parse(r.Start)
		return err
	case "range":
		a, err := parse(r.Start)
		if err != nil {
			return err
		}
		b, err := parse(r.End)
		if err != nil {
			return err
		}
		if !b.After(a) {
			return fmt.Errorf("empty range")
		}
		return nil
	}
	return fmt.Errorf("unknown type %q", r.Type)
}
