package datetime

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// choice is one reading of part of the input. weight is how likely it is.
type choice[T any] struct {
	val    T
	weight float64
}

type reading struct {
	result     Result
	confidence float64
}

type resolved struct {
	readings []reading // best first
	unused   []item    // understood, but not part of the answer
	warnings []string
}

type resolver struct {
	now  time.Time // in loc
	loc  *time.Location
	opts options
}

// parts collects the items that describe one point or period.
type parts struct {
	clock    *clock
	daypart  daypart
	day      *day
	weekday  *weekdayRef
	week     *period
	month    *period
	quarter  *period
	year     *period
	weekend  *period
	third    third
	span     *span
	num      int // a bare number, 0 if none
	now      bool
	instant  *time.Time
	altMonth int

	items  []item
	unused []item
}

func collect(items []item) parts {
	var p parts
	for _, it := range items {
		it := it
		used := false
		setPeriod := func(v period) bool {
			slot := map[periodUnit]**period{week: &p.week, month: &p.month, quarter: &p.quarter, year: &p.year, weekend: &p.weekend}[v.unit]
			if *slot != nil {
				return false
			}
			*slot = &v
			return true
		}
		switch it.kind {
		case kClock:
			if used = p.clock == nil; used {
				p.clock = &it.clock
			}
		case kDaypart:
			names := it.day.rel // "tonight" also sets the day
			if used = p.daypart == noDaypart && !(names && p.day != nil); used {
				p.daypart = it.daypart
				if names {
					p.day = &it.day
				}
			}
		case kDay:
			switch {
			case it.day.rel || it.day.d > 0:
				if used = p.day == nil; used {
					p.day = &it.day
				}
			default:
				used = p.month == nil && setPeriod(period{unit: month, n: it.day.m})
				if used && it.day.y > 0 {
					setPeriod(period{unit: year, n: it.day.y})
				}
			}
		case kWeekday:
			if used = p.weekday == nil; used {
				p.weekday = &it.weekday
			}
		case kPeriod:
			if used = setPeriod(it.period); used && it.altMonth > 0 {
				p.altMonth = it.altMonth
			}
		case kThird:
			if used = p.third == 0; used {
				p.third = it.third
				if it.weak {
					setPeriod(it.period)
				}
			}
		case kDuration:
			if used = p.span == nil; used {
				p.span = &it.span
			}
		case kNumber:
			if used = p.num == 0 && it.num > 0; used {
				p.num = it.num
			}
		case kNow:
			p.now, used = true, true
		case kInstant:
			if used = p.instant == nil; used {
				p.instant = &it.instant
			}
		}
		if used {
			p.items = append(p.items, it)
		} else {
			p.unused = append(p.unused, it)
		}
	}
	return p
}

func (p *parts) hasDay() bool    { return p.day != nil || p.weekday != nil }
func (p *parts) hasPeriod() bool { return p.periodUnit() >= 0 }

func (p *parts) periodUnit() periodUnit {
	switch {
	case p.weekend != nil:
		return weekend
	case p.week != nil:
		return week
	case p.month != nil:
		return month
	case p.quarter != nil:
		return quarter
	case p.year != nil:
		return year
	}
	return -1
}

// drop marks items of these kinds as unused.
func (p *parts) drop(match func(item) bool) {
	var keep []item
	for _, it := range p.items {
		if match(it) {
			p.unused = append(p.unused, it)
		} else {
			keep = append(keep, it)
		}
	}
	p.items = keep
}

func isPeriodItem(units ...periodUnit) func(item) bool {
	return func(it item) bool {
		u := it.period.unit
		switch {
		case it.kind == kDay && !it.day.rel && it.day.d == 0:
			u = month
		case it.kind != kPeriod && !(it.kind == kThird && it.weak):
			return false
		}
		for _, want := range units {
			if u == want {
				return true
			}
		}
		return false
	}
}

func isKind(kinds ...kind) func(item) bool {
	return func(it item) bool {
		for _, k := range kinds {
			if it.kind == k {
				return true
			}
		}
		return false
	}
}

// Civil dates are UTC midnights so day arithmetic never meets a DST change.
func civil(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func (r *resolver) today() time.Time {
	return civil(r.now.Year(), int(r.now.Month()), r.now.Day())
}

func (r *resolver) at(d time.Time, h, m, s int) time.Time {
	t := time.Date(d.Year(), d.Month(), d.Day(), h, m, s, 0, r.loc)
	wall := time.Date(d.Year(), d.Month(), d.Day(), h, m, s, 0, time.UTC)
	if t.Hour() != wall.Hour() || t.Minute() != wall.Minute() {
		// Skipped by a clock change. Counting with the old offset moves it forward.
		_, offset := t.Add(-3 * time.Hour).Zone()
		t = wall.Add(-time.Duration(offset) * time.Second).In(r.loc)
	}
	return t
}

// closest picks from ascending candidates according to options.prefer.
func (r *resolver) closest(cands []time.Time, ref time.Time, allowRef bool) time.Time {
	var before, after *time.Time
	for i := range cands {
		c := cands[i]
		if c.After(ref) || (allowRef && c.Equal(ref)) {
			if after == nil {
				after = &c
			}
		}
		if c.Before(ref) || (allowRef && c.Equal(ref)) {
			before = &c
		}
	}
	switch {
	case after == nil && before == nil:
		return ref
	case after == nil:
		return *before
	case before == nil:
		return *after
	case r.opts.Prefer == "past":
		return *before
	case r.opts.Prefer == "nearest" && ref.Sub(*before) < after.Sub(ref):
		return *before
	}
	return *after
}

func (r *resolver) weekStart(d time.Time) time.Time {
	first := 1
	if r.opts.WeekStart == "sunday" {
		first = 0
	}
	return d.AddDate(0, 0, -((int(d.Weekday()) - first + 7) % 7))
}

// hour is a clock reading; shift is 1 when it falls after midnight of the named day.
type hour struct{ h, m, s, shift int }

func (h hour) seconds() int { return (h.shift*24+h.h)*3600 + h.m*60 + h.s }

func (c clock) qualified(dp daypart) bool { return c.mer != unknownMeridiem || dp != noDaypart }

// readings lists what the clock can mean. Ambiguous hours lean towards waking hours.
func (c clock) readings(dp daypart) []choice[hour] {
	at := func(h, shift int) hour { return hour{h % 24, c.m, c.s, shift + h/24} }
	one := func(h, shift int) []choice[hour] { return []choice[hour]{{at(h, shift), 1}} }
	h12 := c.h % 12
	switch c.mer {
	case clock24:
		if c.midnight {
			return []choice[hour]{{at(0, 1), 0.7}, {at(0, 0), 0.3}}
		}
		return one(c.h, 0)
	case am:
		return one(h12, 0)
	case pm:
		return one(h12+12, 0)
	}
	switch dp {
	case morning:
		return one(h12, 0)
	case noon:
		if c.h >= 10 {
			return one(c.h, 0)
		}
		return one(c.h+12, 0)
	case afternoon:
		return one(h12+12, 0)
	case evening:
		if c.h == 12 {
			return one(0, 1)
		}
		return one(c.h+12, 0)
	case night:
		switch {
		case c.h == 12:
			return []choice[hour]{{at(0, 1), 0.75}, {at(0, 0), 0.25}}
		case c.h >= 6:
			return one(c.h+12, 0)
		}
		return []choice[hour]{{at(c.h, 1), 0.6}, {at(c.h, 0), 0.4}}
	}
	switch {
	case c.h == 12:
		return []choice[hour]{{at(12, 0), 0.8}, {at(0, 1), 0.2}}
	case c.h <= 6:
		return []choice[hour]{{at(c.h+12, 0), 0.65}, {at(c.h, 0), 0.35}}
	}
	return []choice[hour]{{at(c.h, 0), 0.65}, {at(c.h+12, 0), 0.35}}
}

// dates resolves the named day. passed tells whether the wanted time is already
// over today, which moves a bare weekday or date to its next occurrence.
func (r *resolver) dates(p *parts, passed bool, out *resolved) []choice[time.Time] {
	one := func(t time.Time) []choice[time.Time] { return []choice[time.Time]{{t, 1}} }
	today := r.today()
	if p.day != nil {
		d := *p.day
		if d.rel {
			p.dropPeriods(week, month, quarter, year, weekend)
			p.checkWeekday(today.AddDate(0, 0, d.off), out)
			return one(today.AddDate(0, 0, d.off))
		}
		read := func(d day) (time.Time, bool) {
			y, m := d.y, d.m
			if y == 0 && p.year != nil {
				y = p.year.year(r)
			}
			if m == 0 && p.month != nil {
				if m = p.month.n; m == 0 {
					first := civil(today.Year(), int(today.Month())+p.month.off, 1)
					y, m = first.Year(), int(first.Month())
				}
			}
			switch {
			case y > 0 && m > 0:
				return civil(y, m, d.d), validDate(y, m, d.d)
			case y > 0:
				return time.Time{}, false
			}
			var cands []time.Time
			if m > 0 {
				for y := today.Year() - 8; y <= today.Year()+8; y++ {
					if validDate(y, m, d.d) {
						cands = append(cands, civil(y, m, d.d))
					}
				}
			} else {
				for k := -3; k <= 3; k++ {
					first := civil(today.Year(), int(today.Month())+k, 1)
					if validDate(first.Year(), int(first.Month()), d.d) {
						cands = append(cands, civil(first.Year(), int(first.Month()), d.d))
					}
				}
			}
			return r.closest(cands, today, !passed), len(cands) > 0
		}
		main, ok := read(d)
		if !ok {
			out.warnings = append(out.warnings, "That day does not exist in the calendar.")
			return nil
		}
		p.dropPeriods(week, quarter, weekend)
		p.checkWeekday(main, out)
		if d.mung {
			out.warnings = append(out.warnings, `"Mùng" often marks a lunar date. This was read as a calendar date.`)
			return []choice[time.Time]{{main, 0.6}}
		}
		if d.swapped != nil {
			if other, ok := read(*d.swapped); ok {
				out.warnings = append(out.warnings, "Day and month could be swapped. Set context.country to settle the order.")
				return []choice[time.Time]{{main, 0.75}, {other, 0.25}}
			}
		}
		return one(main)
	}

	if p.weekday == nil {
		return nil
	}
	w := *p.weekday
	p.dropPeriods(month, quarter, year, weekend)
	if p.week != nil {
		start := r.weekStart(today).AddDate(0, 0, 7*p.week.off)
		return one(start.AddDate(0, 0, (int(w.d)-int(start.Weekday())+7)%7))
	}
	diff := (int(w.d) - int(today.Weekday()) + 7) % 7 // days until it, 0 today
	after := today.AddDate(0, 0, (diff+6)%7+1)        // strictly after today
	switch w.mod {
	case thisWeekday:
		start := r.weekStart(today)
		return one(start.AddDate(0, 0, (int(w.d)-int(start.Weekday())+7)%7))
	case afterWeekday:
		return one(after)
	case lastWeekday:
		return one(after.AddDate(0, 0, -7-7*b2i(diff == 0)))
	case nextWeekday:
		name := w.d.String()
		out.warnings = append(out.warnings, fmt.Sprintf(`"next %s" can mean this coming %s or the one after.`, name, name))
		return []choice[time.Time]{{after, 0.71}, {after.AddDate(0, 0, 7), 0.29}}
	}
	on := today.AddDate(0, 0, diff)
	return one(r.closest([]time.Time{on.AddDate(0, 0, -7), on, on.AddDate(0, 0, 7)}, today, !passed))
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (p *parts) dropPeriods(units ...periodUnit) { p.drop(isPeriodItem(units...)) }

// checkWeekday handles "thứ 6 ngày 24/12" where the weekday only repeats the date.
func (p *parts) checkWeekday(d time.Time, out *resolved) {
	if p.weekday != nil && p.weekday.d != d.Weekday() {
		out.warnings = append(out.warnings, fmt.Sprintf("%s is a %s, not a %s.", d.Format(time.DateOnly), d.Weekday(), p.weekday.d))
		p.drop(isKind(kWeekday))
	}
}

func (p period) year(r *resolver) int {
	if p.n > 0 {
		return p.n
	}
	return r.now.Year() + p.off
}

// period resolves weeks, months, quarters, years and parts of them. end is exclusive.
func (r *resolver) period(p *parts, out *resolved) (start, end time.Time, gran string, weight float64) {
	today := r.today()
	weight = 1
	vague := func(what string) {
		out.warnings = append(out.warnings, "Vague period. "+what)
		weight = 0.65
	}
	pick := func(step int, n int, perYear int) time.Time {
		// The named month or quarter, closest by options.prefer. One in progress counts.
		if p.year != nil {
			return civil(p.year.year(r), (n-1)*step+1, 1)
		}
		current := civil(today.Year(), (int(today.Month())-1)/step*step+1, 1)
		var cands []time.Time
		for y := -1; y <= 1; y++ {
			cands = append(cands, civil(today.Year()+y, (n-1)*step+1, 1))
		}
		return r.closest(cands, current, true)
	}
	switch p.periodUnit() {
	case weekend:
		start = r.weekStart(today)
		start = start.AddDate(0, 0, (6-int(start.Weekday())+7)%7+7*p.weekend.off)
		p.dropPeriods(week, month, quarter, year)
		return start, start.AddDate(0, 0, 2), "day", 1
	case week:
		start = r.weekStart(today).AddDate(0, 0, 7*p.week.off)
		p.dropPeriods(month, quarter, year)
		if p.third == 0 {
			return start, start.AddDate(0, 0, 7), "week", 1
		}
		vague("The range covers part of the working week.")
		from := map[third]int{early: 1, middle: 3, late: 4}[p.third]
		start = start.AddDate(0, 0, (from-int(start.Weekday())+7)%7)
		return start, start.AddDate(0, 0, 2), "day", weight
	case month:
		if p.month.n > 0 {
			start = pick(1, p.month.n, 12)
		} else {
			start = civil(today.Year(), int(today.Month())+p.month.off, 1)
			p.dropPeriods(year)
		}
		p.dropPeriods(quarter)
		next := start.AddDate(0, 1, 0)
		switch p.third {
		case early:
			vague("The range covers the 1st to the 10th.")
			return start, start.AddDate(0, 0, 10), "day", weight
		case middle:
			vague("The range covers the 11th to the 20th.")
			return start.AddDate(0, 0, 10), start.AddDate(0, 0, 20), "day", weight
		case late:
			vague("The range covers the 21st to the end of the month.")
			return start.AddDate(0, 0, 20), next, "day", weight
		}
		return start, next, "month", 1
	case quarter:
		if p.quarter.n > 0 {
			start = pick(3, p.quarter.n, 4)
		} else {
			start = civil(today.Year(), (int(today.Month())-1)/3*3+1+3*p.quarter.off, 1)
			p.dropPeriods(year)
		}
		end = start.AddDate(0, 3, 0)
		if p.third > 0 {
			vague("The range covers one month of the quarter.")
			start = start.AddDate(0, int(p.third)-1, 0)
			end = start.AddDate(0, 1, 0)
		}
		return start, end, "month", weight
	}
	y := p.year.year(r)
	switch p.third {
	case early:
		vague("The range covers January to March.")
		return civil(y, 1, 1), civil(y, 4, 1), "month", weight
	case middle:
		vague("The range covers May to August.")
		return civil(y, 5, 1), civil(y, 9, 1), "month", weight
	case late:
		vague("The range covers October to December.")
		return civil(y, 10, 1), civil(y+1, 1, 1), "month", weight
	}
	return civil(y, 1, 1), civil(y+1, 1, 1), "year", 1
}

func (r *resolver) instant(t time.Time, gran string) Result {
	return Result{Type: "instant", Start: t.In(r.loc).Format(time.RFC3339), Granularity: gran}
}

func dateResult(d time.Time) Result {
	return Result{Type: "date", Start: d.Format(time.DateOnly), Granularity: "day"}
}

func (r *resolver) timeRange(a, b time.Time, gran string) Result {
	return Result{Type: "range", Start: a.In(r.loc).Format(time.RFC3339), End: b.In(r.loc).Format(time.RFC3339), Granularity: gran}
}

func dateRange(a, b time.Time, gran string) Result {
	return Result{Type: "range", Start: a.Format(time.DateOnly), End: b.Format(time.DateOnly), Granularity: gran}
}

var granularities = map[unit]string{uSecond: "second", uMinute: "minute", uHour: "hour", uDay: "day", uWeek: "week", uMonth: "month", uYear: "year"}

func finer(a, b string) string {
	for _, g := range []string{"second", "minute", "hour"} {
		if a == g || b == g {
			return g
		}
	}
	return a
}

// iso renders an ISO 8601 duration. Weeks can't be mixed with other units.
func (sp span) iso() string {
	if sp.weeksOnly && sp.seconds == 0 && sp.months == 0 && sp.years == 0 {
		return fmt.Sprintf("P%dW", sp.days/7)
	}
	var b strings.Builder
	b.WriteByte('P')
	for _, f := range []struct {
		n int
		u byte
	}{{sp.years, 'Y'}, {sp.months, 'M'}, {sp.days, 'D'}} {
		if f.n > 0 {
			fmt.Fprintf(&b, "%d%c", f.n, f.u)
		}
	}
	if sp.seconds > 0 {
		b.WriteByte('T')
		for _, f := range []struct {
			n int64
			u byte
		}{{sp.seconds / 3600, 'H'}, {sp.seconds / 60 % 60, 'M'}, {sp.seconds % 60, 'S'}} {
			if f.n > 0 {
				fmt.Fprintf(&b, "%d%c", f.n, f.u)
			}
		}
	}
	if b.Len() == 1 {
		return "PT0S"
	}
	return b.String()
}

// shift moves t by the span. Jan 31 plus a month is the last day of February.
func (sp span) shift(t time.Time, sign int) time.Time {
	months := sign * (sp.years*12 + sp.months)
	first := time.Date(t.Year(), t.Month()+time.Month(months), 1, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
	d := min(t.Day(), daysIn(first.Year(), int(first.Month())))
	moved := time.Date(first.Year(), first.Month(), d+sign*sp.days, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
	return moved.Add(time.Duration(sign) * time.Duration(sp.seconds) * time.Second)
}

func (r *resolver) single(p parts) (out resolved) {
	defer func() { out.unused = append(out.unused, p.unused...) }()
	one := func(res Result, conf float64) { out.readings = append(out.readings, reading{res, conf}) }
	p.drop(isKind(kNumber))

	switch {
	case p.instant != nil:
		p.drop(func(it item) bool { return it.kind != kInstant })
		one(r.instant(*p.instant, "second"), 0.99)

	case p.now && p.clock == nil && !p.hasDay() && p.span == nil:
		p.drop(func(it item) bool { return it.kind != kNow })
		one(r.instant(r.now.Truncate(time.Second), "second"), 0.97)

	case p.span != nil && p.span.dir != plain, p.span != nil && p.clock == nil && p.daypart == noDaypart && !p.hasDay():
		r.length(&p, &out)

	case p.clock != nil:
		r.clockTime(&p, &out)

	case p.daypart != noDaypart:
		r.partOfDay(&p, &out)

	case p.hasDay():
		p.drop(isKind(kDuration, kThird))
		for _, d := range r.dates(&p, false, &out) {
			one(dateResult(d.val), 0.97*d.weight)
		}

	case p.hasPeriod():
		a, b, gran, w := r.period(&p, &out)
		one(dateRange(a, b, gran), 0.95*w)
		if p.altMonth > 0 {
			q := p
			q.month, q.altMonth = &period{unit: month, n: p.altMonth}, 0
			a, b, gran, _ = r.period(&q, &resolved{})
			out.readings[0].confidence = 0.75
			one(dateRange(a, b, gran), 0.2)
			out.warnings = append(out.warnings, `Without accents, "thang sau" can mean next month or June.`)
		}
	}
	return out
}

// length handles durations, alone or counted from the reference time.
func (r *resolver) length(p *parts, out *resolved) {
	sp := *p.span
	one := func(res Result, conf float64) { out.readings = append(out.readings, reading{res, conf}) }
	duration := Result{Type: "duration", Duration: sp.iso(), Granularity: ""}
	sign := 1
	if sp.dir == back || sp.dir == windowBack {
		sign = -1
	}
	p.dropPeriods(week, month, quarter, year, weekend)
	p.drop(isKind(kWeekday, kDay, kThird))
	target := sp.shift(r.now.Truncate(time.Second), sign)
	day := civil(target.Year(), int(target.Month()), target.Day())
	point := r.instant(target, granularities[sp.gran])
	if sp.seconds == 0 {
		point = dateResult(day)
	}

	// "3 days from now at 9am"
	if sp.seconds == 0 && sp.dir != plain && p.clock != nil {
		for _, h := range p.clock.readings(p.daypart) {
			t := r.at(day.AddDate(0, 0, h.val.shift), h.val.h, h.val.m, h.val.s)
			one(r.instant(t, p.clock.gran), 0.93*h.weight)
		}
		return
	}
	p.drop(isKind(kClock, kDaypart))
	switch sp.dir {
	case plain:
		one(duration, 0.97)
	case ahead:
		// The contract files "in 3 days" under durations; the moment itself is the other reading.
		one(duration, 0.6)
		one(point, 0.4)
	case back:
		one(point, 0.95)
	case windowAhead, windowBack:
		a, b := r.now.Truncate(time.Second), target
		today := r.today()
		if sp.seconds == 0 {
			if sign > 0 {
				one(dateRange(today, day, "day"), 0.8)
			} else {
				one(dateRange(day, today, "day"), 0.8)
			}
			return
		}
		if sign < 0 {
			a, b = b, a
		}
		one(r.timeRange(a, b, granularities[sp.gran]), 0.8)
	}
}

func (r *resolver) clockTime(p *parts, out *resolved) {
	c := *p.clock
	hours := c.readings(p.daypart)
	p.drop(isKind(kNow))
	if p.hasDay() {
		p.drop(isKind(kThird))
	}
	if p.hasDay() && p.day != nil && p.day.rel && p.daypart == evening && c.h <= 4 && c.mer == unknownMeridiem {
		p.daypart = night // "tonight at 2"
		hours = c.readings(night)
	}

	if p.day != nil && p.day.rel && p.day.off == 0 && p.daypart == night {
		hours = []choice[hour]{{hours[0].val, 1}} // "đêm nay" is the coming night
	}

	// Only a week, month or year: there is no single day to put the time on.
	if !p.hasDay() && p.hasPeriod() {
		p.drop(isKind(kClock, kDaypart, kDuration))
		a, b, gran, w := r.period(p, out)
		out.warnings = append(out.warnings, "A time needs a day. Only the period was used.")
		out.readings = append(out.readings, reading{dateRange(a, b, gran), 0.6 * w})
		return
	}

	emit := func(t time.Time, weight float64) {
		res := r.instant(t, c.gran)
		if p.span != nil && p.span.dir == plain { // "3pm for 2 hours"
			res = r.timeRange(t, p.span.shift(t, 1), finer(c.gran, granularities[p.span.gran]))
		}
		out.readings = append(out.readings, reading{res, 0.95 * weight})
	}

	if !p.hasDay() {
		for _, h := range hours {
			var cands []time.Time
			for k := -2; k <= 2; k++ {
				cands = append(cands, r.at(r.today().AddDate(0, 0, k), h.val.h, h.val.m, h.val.s))
			}
			emit(r.closest(cands, r.now, false), 0.97*h.weight)
		}
		// Both midnight readings land on the same night when no day is named.
		if len(out.readings) == 2 && out.readings[0].result == out.readings[1].result {
			out.readings = out.readings[:1]
			out.readings[0].confidence = 0.92
		}
		if c.asSpan != nil && p.daypart == noDaypart && p.span == nil {
			for i := range out.readings {
				out.readings[i].confidence *= 0.8
			}
			out.readings = append(out.readings, reading{Result{Type: "duration", Duration: c.asSpan.iso()}, 0.2})
		}
		return
	}

	for i, h := range hours {
		on := func(d time.Time) time.Time { return r.at(d.AddDate(0, 0, h.val.shift), h.val.h, h.val.m, h.val.s) }
		passed := !on(r.today()).After(r.now)
		sink := out
		if i > 0 {
			sink = &resolved{} // same warnings again
		}
		for j, d := range r.dates(p, passed, sink) {
			if i > 0 && j > 0 {
				break // both parts being the unlikely reading isn't worth listing
			}
			t := on(d.val)
			if want := h.val; t.Hour() != want.h || t.Minute() != want.m {
				sink.warnings = append(sink.warnings, "That local time is skipped by a clock change, so it was moved forward.")
			}
			emit(t, h.weight*d.weight)
		}
	}
}

func (r *resolver) partOfDay(p *parts, out *resolved) {
	hours := map[daypart][2]int{morning: {6, 12}, noon: {11, 13}, afternoon: {12, 18}, evening: {18, 24}, night: {21, 29}}[p.daypart]
	p.drop(isKind(kDuration))
	if p.hasDay() {
		p.drop(isKind(kThird))
	}
	if !p.hasDay() && p.hasPeriod() {
		p.drop(isKind(kDaypart))
		a, b, gran, w := r.period(p, out)
		out.readings = append(out.readings, reading{dateRange(a, b, gran), 0.6 * w})
		return
	}
	on := func(d time.Time) (time.Time, time.Time) { return r.at(d, hours[0], 0, 0), r.at(d, hours[1], 0, 0) }
	_, end := on(r.today())
	passed := !end.After(r.now)
	days := []choice[time.Time]{{r.today(), 0.9}}
	if p.hasDay() {
		days = r.dates(p, passed, out)
	} else if start, _ := on(r.today()); (passed && r.opts.Prefer == "future") || (start.After(r.now) && r.opts.Prefer == "past") {
		step := 1
		if !passed {
			step = -1
		}
		days[0].val = r.today().AddDate(0, 0, step)
	}
	for _, d := range days {
		a, b := on(d.val)
		out.readings = append(out.readings, reading{r.timeRange(a, b, "hour"), 0.85 * d.weight})
	}
}

// between resolves "A to B". ok is false when the two sides don't form a range.
func (r *resolver) between(left, right []item) (out resolved, ok bool) {
	L, R := collect(left), collect(right)
	if len(L.items) == 0 || len(R.items) == 0 || L.span != nil || R.span != nil {
		return out, false
	}
	hours := func(p *parts) bool {
		return p.num > 0 && p.num <= 24 && !(p.day != nil && !p.day.rel) && !p.hasPeriod()
	}
	if L.clock == nil && R.clock == nil && hours(&L) && hours(&R) && (L.hasDay() || R.hasDay()) {
		L.clock = &clock{h: L.num, gran: "hour"} // "from 9 to 5 tomorrow"
		if L.num > 12 {
			L.clock.mer = clock24
		}
	}
	if L.now {
		return r.untilFrom(&L, &R)
	}
	// Words a range can't use stay visible as unused.
	if L.clock != nil || R.clock != nil {
		out, ok = r.clocksBetween(&L, &R)
	} else {
		out, ok = r.daysBetween(&L, &R)
	}
	out.unused = append(out.unused, L.unused...)
	out.unused = append(out.unused, R.unused...)
	return out, ok
}

func (r *resolver) clocksBetween(L, R *parts) (out resolved, ok bool) {
	asClock := func(p *parts) *clock {
		if p.clock != nil {
			return p.clock
		}
		if p.num > 0 && p.num <= 24 {
			c := clock{h: p.num, gran: "hour"}
			if c.h > 12 {
				c.mer = clock24
			}
			return &c
		}
		return nil
	}
	a, b := asClock(L), asClock(R)
	if a == nil || b == nil || (!L.hasDay() && L.hasPeriod()) || (!R.hasDay() && R.hasPeriod()) {
		return out, false
	}
	gran := finer(a.gran, b.gran)

	// Every hour the side could mean within one day.
	options := func(c *clock, dp daypart) []hour {
		if c.qualified(dp) {
			return []hour{c.readings(dp)[0].val}
		}
		h := c.h % 12
		return []hour{{h, c.m, c.s, 0}, {h + 12, c.m, c.s, 0}}
	}
	firstAfter := func(opts []hour, t hour) hour {
		for _, o := range opts {
			if o.seconds() > t.seconds() {
				return o
			}
		}
		o := opts[0] // past midnight
		o.shift = t.shift + 1
		if len(opts) == 1 && opts[0].shift > t.shift {
			o.shift = opts[0].shift
		}
		return o
	}
	type pair struct {
		a, b   hour
		weight float64
	}
	var pairs []pair
	as, bs := options(a, L.daypart), options(b, R.daypart)
	sameDay := !(L.hasDay() && R.hasDay())
	switch {
	case !sameDay:
		pairs = []pair{{a.readings(L.daypart)[0].val, b.readings(R.daypart)[0].val, 0.9}}
		if !a.qualified(L.daypart) || !b.qualified(R.daypart) {
			pairs[0].weight = 0.65
		}
	case a.qualified(L.daypart):
		pairs = []pair{{as[0], firstAfter(bs, as[0]), 0.95}}
	case b.qualified(R.daypart):
		// "2 to 4pm", "11 to 1pm": the latest start that comes before the end.
		best := as[0]
		for _, o := range as {
			if o.seconds() < bs[0].seconds() {
				best = o
			}
		}
		pairs = []pair{{best, firstAfter(bs, best), 0.95}}
	default:
		for _, c := range a.readings(noDaypart) {
			start := c.val
			start.shift = 0
			pairs = append(pairs, pair{start, firstAfter(bs, start), c.weight})
		}
	}

	for i, p := range pairs {
		sink := &out
		if i > 0 {
			sink = &resolved{}
		}
		from := func(d time.Time) time.Time { return r.at(d.AddDate(0, 0, p.a.shift), p.a.h, p.a.m, p.a.s) }
		to := func(d time.Time) time.Time { return r.at(d.AddDate(0, 0, p.b.shift), p.b.h, p.b.m, p.b.s) }
		// A range still in progress counts as upcoming.
		passed := !to(r.today()).After(r.now)
		switch {
		case sameDay && (L.hasDay() || R.hasDay()):
			side := L
			if R.hasDay() {
				side = R
				if side.week == nil && L.week != nil {
					side.week = L.week
				}
			} else if side.week == nil && R.week != nil {
				side.week = R.week
			}
			for j, d := range r.dates(side, passed, sink) {
				if i == 0 || j == 0 {
					out.readings = append(out.readings, reading{r.timeRange(from(d.val), to(d.val), gran), 0.95 * p.weight * d.weight})
				}
			}
		case sameDay:
			day := r.today()
			if passed && r.opts.Prefer == "future" {
				day = day.AddDate(0, 0, 1)
			} else if r.opts.Prefer == "past" && from(day).After(r.now) {
				day = day.AddDate(0, 0, -1)
			}
			out.readings = append(out.readings, reading{r.timeRange(from(day), to(day), gran), 0.92 * p.weight})
		default:
			ld := r.dates(L, !from(r.today()).After(r.now), sink)
			if len(ld) == 0 {
				return out, false
			}
			rd := r.from(ld[0].val).dates(R, false, sink)
			if len(rd) == 0 || !to(rd[0].val).After(from(ld[0].val)) {
				return out, false
			}
			out.readings = append(out.readings, reading{r.timeRange(from(ld[0].val), to(rd[0].val), gran), p.weight * ld[0].weight * rd[0].weight})
		}
	}
	if len(L.items) > 0 && L.clock == nil && L.num == 0 {
		return out, false
	}
	return out, len(out.readings) > 0
}

// from is the resolver as seen from another day, for the end of a range.
func (r *resolver) from(d time.Time) *resolver {
	next := *r
	next.now = r.at(d, 0, 0, 0)
	next.opts.Prefer = "future"
	return &next
}

func (r *resolver) daysBetween(L, R *parts) (out resolved, ok bool) {
	if L.daypart != noDaypart || R.daypart != noDaypart || L.now || R.now || L.instant != nil || R.instant != nil {
		return out, false
	}
	calendar := func(p *parts) bool { return p.day != nil && !p.day.rel }
	// Fill in what one side leaves out: "24 - 26/12", "Dec 24 - 26, 2026", "tháng 3 - 5".
	if L.num > 0 && !L.hasDay() && !L.hasPeriod() {
		switch {
		case calendar(R) && L.num <= 31:
			L.day = &day{d: L.num}
		case R.month != nil && R.month.n > 0 && !R.hasDay() && L.num <= 12:
			L.month = &period{unit: month, n: L.num}
		}
	}
	if R.num > 0 && !R.hasDay() && R.month == nil && R.week == nil {
		switch {
		case calendar(L) && R.num <= 31:
			R.day = &day{d: R.num, m: L.day.m, y: L.day.y}
		case L.weekday != nil && R.num >= 2 && R.num <= 7:
			R.weekday = &weekdayRef{d: time.Weekday(R.num - 1)}
		case L.month != nil && L.month.n > 0 && R.num <= 12:
			R.month = &period{unit: month, n: R.num}
		}
	}
	if calendar(L) && calendar(R) {
		l, rr := *L.day, *R.day
		if l.swapped == nil || rr.swapped == nil {
			l.swapped, rr.swapped = nil, nil // one side settles the day/month order
		}
		if l.m == 0 && L.month == nil {
			l.m = rr.m
			if l.m == 0 && R.month != nil {
				L.month = R.month
			}
		}
		if rr.m == 0 && R.month == nil && l.m > 0 && rr.d > l.d {
			rr.m = l.m
		}
		if l.y == 0 && L.year == nil {
			if l.y = rr.y; l.y == 0 && R.year != nil {
				l.y = R.year.year(r)
			}
			if l.y > 0 && rr.m > 0 && l.m > rr.m {
				l.y-- // "28/12 - 3/1/2027"
			}
		}
		if rr.y == 0 && R.year == nil && rr.m == l.m && rr.d > l.d {
			rr.y = l.y
		}
		L.day, R.day = &l, &rr
	}
	if L.weekday != nil && R.weekday != nil && L.week == nil && R.week != nil {
		L.week = R.week
	}
	if L.month != nil && R.month != nil && L.year == nil && R.year != nil {
		L.year = R.year
	}

	bounds := func(r *resolver, p *parts) (a, b time.Time, gran string, weight float64, ok bool) {
		if p.hasDay() {
			d := r.dates(p, false, &out)
			if len(d) == 0 {
				return a, b, "", 0, false
			}
			return d[0].val, d[0].val.AddDate(0, 0, 1), "day", d[0].weight, true
		}
		if p.hasPeriod() {
			a, b, gran, weight = r.period(p, &out)
			return a, b, gran, weight, true
		}
		return a, b, "", 0, false
	}
	a, _, ga, wa, okA := bounds(r, L)
	if !okA {
		return out, false
	}
	_, b, gb, wb, okB := bounds(r, R)
	if okB && !b.After(a) || (okB && R.weekday != nil && R.week == nil) {
		_, b, gb, wb, okB = bounds(r.from(a), R)
	}
	if !okB || !b.After(a) {
		return out, false
	}
	if ga != gb {
		ga = "day"
	}
	out.readings = []reading{{dateRange(a, b, ga), 0.93 * math.Min(wa, wb)}}
	return out, true
}

// untilFrom handles "from now to Friday": the last day is included.
func (r *resolver) untilFrom(L, R *parts) (out resolved, ok bool) {
	if len(L.items) > 1 || R.daypart != noDaypart && R.clock == nil {
		return out, false
	}
	start := r.now.Truncate(time.Second)
	switch {
	case R.clock != nil:
		out = r.single(*R)
		for i, rd := range out.readings {
			end, err := time.Parse(time.RFC3339, rd.result.Start)
			if err != nil || !end.After(start) {
				return out, false
			}
			out.readings[i].result = r.timeRange(start, end, rd.result.Granularity)
		}
	case R.hasDay():
		for _, d := range r.dates(R, false, &out) {
			end := r.at(d.val.AddDate(0, 0, 1), 0, 0, 0)
			if !end.After(start) {
				return out, false
			}
			out.readings = append(out.readings, reading{r.timeRange(start, end, "day"), 0.85 * d.weight})
		}
	}
	return out, len(out.readings) > 0
}

// offsetFrom handles "a week from Friday".
func (r *resolver) offsetFrom(sp span, anchor []item) (out resolved, ok bool) {
	p := collect(anchor)
	if sp.dir != plain || sp.seconds != 0 || !p.hasDay() || p.clock != nil || p.daypart != noDaypart {
		return out, false
	}
	for _, d := range r.dates(&p, false, &out) {
		out.readings = append(out.readings, reading{dateResult(sp.shift(d.val, 1)), 0.93 * d.weight})
	}
	out.unused = p.unused
	return out, len(out.readings) > 0
}
