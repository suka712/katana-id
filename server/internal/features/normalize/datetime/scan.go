package datetime

import (
	"time"
)

type kind int

const (
	kFiller kind = iota
	kConnector
	kClock
	kDaypart
	kDay
	kWeekday
	kPeriod
	kThird
	kDuration
	kNumber
	kNow
	kInstant
	kLunar
	kRecurring
	kBadDate
)

type meridiem int

const (
	unknownMeridiem meridiem = iota // could be AM or PM
	am
	pm
	clock24 // written in 24-hour style
)

type clock struct {
	h, m, s  int
	mer      meridiem
	gran     string
	asSpan   *span // the same words read as a length: "2 giờ 30 phút"
	midnight bool  // "midnight", which may open or close the named day
}

// day is a relative day, or a calendar date where zero fields are unknown.
type day struct {
	rel     bool
	off     int
	y, m, d int
	swapped *day // the other day/month order, when both are possible
	mung    bool // "mùng 3": often a lunar date
}

type weekdayMod int

const (
	bareWeekday weekdayMod = iota
	thisWeekday
	nextWeekday  // English "next Fri", which people read two ways
	afterWeekday // Vietnamese "thứ 6 tới": the first one after today
	lastWeekday
)

type weekdayRef struct {
	d   time.Weekday
	mod weekdayMod
}

type span struct {
	years, months, days int
	seconds             int64
	weeksOnly           bool
	gran                unit
	dir                 direction
}

type item struct {
	kind     kind
	from, to int // tokens
	lang     string

	conn     connector
	clock    clock
	daypart  daypart
	day      day
	weekday  weekdayRef
	period   period
	third    third
	span     span
	num      int
	instant  time.Time
	altMonth int  // "thang sau" without accents can also be June
	weak     bool // a lone "2026": only counts beside something else
}

type scanner struct {
	toks     []token
	vi, en   bool
	dayFirst bool
	// orderKnown is set when the caller named a country, so 3/4 isn't ambiguous.
	orderKnown bool
}

func lookup[T any](s *scanner, t table[T], i int) (T, string, int, bool) {
next:
	for _, p := range t {
		if i+len(p.words) > len(s.toks) || (p.lang == vi && !s.vi) || (p.lang == en && !s.en) {
			continue
		}
		for k, w := range p.words {
			if !s.toks[i+k].matches(w) {
				continue next
			}
		}
		return p.val, p.lang, i + len(p.words), true
	}
	var zero T
	return zero, "", i, false
}

func (s *scanner) is(i int, words ...string) bool {
	if i < 0 || i >= len(s.toks) {
		return false
	}
	for _, w := range words {
		if s.toks[i].matches(w) {
			return true
		}
	}
	return false
}

func (s *scanner) glued(i int) bool { return i < len(s.toks) && s.toks[i].glued }

func (s *scanner) digits(i, min, max int) (int, bool) {
	if i < 0 || i >= len(s.toks) || s.toks[i].num < 0 || s.toks[i].digits < min || s.toks[i].digits > max {
		return 0, false
	}
	return s.toks[i].num, true
}

var viOnes = []string{"", "một", "hai", "ba", "bốn", "năm", "sáu", "bảy", "tám", "chín"}
var enNumbers = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15, "sixteen": 16, "seventeen": 17,
	"eighteen": 18, "nineteen": 19, "twenty": 20, "thirty": 30, "forty": 40, "fifty": 50,
}

// number reads up to 99 in digits or words.
func (s *scanner) number(i int) (n, next int, ok bool) {
	if n, ok := s.digits(i, 1, 2); ok {
		return n, i + 1, true
	}
	if i >= len(s.toks) {
		return 0, i, false
	}
	if s.en {
		if n, ok := enNumbers[s.toks[i].text]; ok {
			if n >= 20 {
				j := i + 1
				if s.is(j, "-") && s.glued(j) {
					j++
				}
				if j < len(s.toks) {
					if one := enNumbers[s.toks[j].text]; one > 0 && one < 10 {
						return n + one, j + 1, true
					}
				}
			}
			return n, i + 1, true
		}
	}
	if !s.vi {
		return 0, i, false
	}
	one := func(k int, after10 bool) int {
		for v := 1; v < len(viOnes); v++ {
			// "mười năm" is ten years; fifteen is "mười lăm".
			if s.is(k, viOnes[v]) && !(after10 && v == 5) {
				return v
			}
		}
		switch {
		case s.is(k, "bẩy"):
			return 7
		case s.is(k, "tư"):
			return 4
		case after10 && s.is(k, "lăm", "nhăm"):
			return 5
		case after10 && s.is(k, "mốt"):
			return 1
		}
		return 0
	}
	if s.is(i, "mười") {
		if v := one(i+1, true); v > 0 {
			return 10 + v, i + 2, true
		}
		return 10, i + 1, true
	}
	v := one(i, false)
	if v == 0 {
		return 0, i, false
	}
	if s.is(i+1, "mươi") {
		if u := one(i+2, true); u > 0 {
			return v*10 + u, i + 3, true
		}
		return v * 10, i + 2, true
	}
	return v, i + 1, true
}

// scan splits the input into items. Tokens no rule knows are left out.
func (s *scanner) scan() []item {
	rules := []func(int) (item, bool){
		s.lunar, s.recurring, s.isoInstant, s.numericDate, s.vietnameseDate, s.englishDate,
		s.duration, s.time, s.words, s.weekdayName, s.connectorOrDaypart, s.rest,
	}
	var items []item
	for i := 0; i < len(s.toks); {
		next := i + 1
		for _, rule := range rules {
			if it, ok := rule(i); ok {
				it.from = i
				items = append(items, it)
				next = it.to
				break
			}
		}
		i = next
	}
	return items
}

func (s *scanner) lunar(i int) (item, bool) {
	_, lang, to, ok := lookup(s, lunarWords, i)
	return item{kind: kLunar, to: to, lang: lang}, ok
}

func (s *scanner) recurring(i int) (item, bool) {
	_, lang, to, ok := lookup(s, recurringWords, i)
	return item{kind: kRecurring, to: to, lang: lang}, ok
}

// isoInstant reads a full timestamp with an offset, such as 2026-12-24T15:30:00+07:00.
func (s *scanner) isoInstant(i int) (item, bool) {
	var f [6]int
	j := i
	for k, sep := range []string{"", "-", "-", "t", ":", ":"} {
		if k == 3 {
			if s.is(j, "t") && s.glued(j) {
				j++
			}
		} else if k > 0 {
			if !s.is(j, sep) || !s.glued(j) || !s.glued(j+1) {
				if k == 5 {
					break // seconds are optional
				}
				return item{}, false
			}
			j++
		}
		size := 2
		if k == 0 {
			size = 4
		}
		n, ok := s.digits(j, size, size)
		if !ok {
			return item{}, false
		}
		f[k] = n
		j++
	}
	if s.is(j, ".") && s.glued(j) && s.glued(j+1) && s.toks[j+1].digits > 0 {
		j += 2
	}
	offset := 0
	switch {
	case s.is(j, "z") && s.glued(j):
		j++
	case s.is(j, "+", "-") && s.glued(j):
		sign := 1
		if s.is(j, "-") {
			sign = -1
		}
		h, ok := s.digits(j+1, 2, 2)
		m, hm := 0, false
		j += 2
		if !ok {
			if hm, isHM := s.digits(j-1, 4, 4); isHM {
				h, m, ok = hm/100, hm%100, true
			}
		} else if s.is(j, ":") {
			if m, hm = s.digits(j+1, 2, 2); hm {
				j += 2
			}
		}
		if !ok || h > 14 || m > 59 {
			return item{}, false
		}
		offset = sign * (h*3600 + m*60)
	default:
		return item{}, false // no offset: read as a date and a time
	}
	if !validDate(f[0], f[1], f[2]) || f[3] > 23 || f[4] > 59 || f[5] > 59 {
		return item{kind: kBadDate, to: j}, true
	}
	t := time.Date(f[0], time.Month(f[1]), f[2], f[3], f[4], f[5], 0, time.FixedZone("", offset))
	return item{kind: kInstant, instant: t, to: j}, true
}

func fullYear(n, digits int) int {
	if digits == 2 {
		return 2000 + n
	}
	return n
}

func validDate(y, m, d int) bool {
	if y < 1 || m < 1 || m > 12 || d < 1 {
		return false
	}
	return d <= daysIn(y, m)
}

func daysIn(y, m int) int { return time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// possibleDay is validDate without a known year, so 29/2 passes.
func possibleDay(m, d int) bool { return validDate(2024, m, d) }

func (s *scanner) numericDate(i int) (item, bool) {
	a, ok := s.digits(i, 1, 4)
	if !ok || !s.is(i+1, "/", "-", ".") || !s.glued(i+1) || !s.glued(i+2) {
		return item{}, false
	}
	sep := s.toks[i+1].text
	b, ok := s.digits(i+2, 1, 4)
	if !ok {
		return item{}, false
	}
	aLen, bLen := s.toks[i].digits, s.toks[i+2].digits
	if s.is(i+3, sep) && s.glued(i+3) && s.glued(i+4) {
		c, ok := s.digits(i+4, 1, 4)
		if !ok || bLen > 2 {
			return item{}, false
		}
		cLen := s.toks[i+4].digits
		to := i + 5
		if aLen == 4 && cLen <= 2 {
			if s.is(to, "t") && s.glued(to) && s.glued(to+1) {
				to++
			}
			if !validDate(a, b, c) {
				return item{kind: kBadDate, to: to}, true
			}
			return item{kind: kDay, day: day{y: a, m: b, d: c}, to: to}, true
		}
		if aLen > 2 || cLen == 1 || cLen == 3 {
			return item{}, false
		}
		y := fullYear(c, cLen)
		return s.ordered(a, b, func(m, d int) bool { return validDate(y, m, d) }, y, to), true
	}
	switch {
	case sep == "/" && aLen <= 2 && bLen == 4:
		if a < 1 || a > 12 {
			return item{kind: kBadDate, to: i + 3}, true
		}
		return item{kind: kDay, day: day{y: b, m: a}, to: i + 3}, true
	case aLen > 2 || bLen > 2:
		return item{}, false
	case sep == "/", sep == "-" && s.is(i-1, "ngày") && !s.is(i+3, "/", "tháng"):
		return s.ordered(a, b, possibleDay, 0, i+3), true
	}
	return item{}, false
}

// ordered decides between day/month and month/day.
func (s *scanner) ordered(a, b int, valid func(m, d int) bool, y, to int) item {
	dm, md := day{y: y, m: b, d: a}, day{y: y, m: a, d: b}
	first, second := dm, md
	if !s.dayFirst {
		first, second = md, dm
	}
	okFirst, okSecond := valid(first.m, first.d), valid(second.m, second.d)
	switch {
	case okFirst && okSecond && a != b:
		if !s.orderKnown {
			first.swapped = &second
		}
		return item{kind: kDay, day: first, to: to}
	case okFirst:
		return item{kind: kDay, day: first, to: to}
	case okSecond:
		return item{kind: kDay, day: second, to: to}
	}
	return item{kind: kBadDate, to: to}
}

// yearAfter reads an optional year: "năm 2026", "/2026", ", 2026".
func (s *scanner) yearAfter(i int, words ...string) (y, next int) {
	j := i
	if s.is(j, words...) {
		j++
	}
	if y, ok := s.digits(j, 4, 4); ok && y >= 1000 && !s.is(j+1, "-", "/", ":") {
		return y, j + 1
	}
	return 0, i
}

func (s *scanner) vietnameseDate(i int) (item, bool) {
	if !s.vi {
		return item{}, false
	}
	if s.is(i, "tháng") {
		// Without accents "thang sau" is usually "next month" (tháng sau), not June.
		if _, _, _, ok := lookup(s, periods, i); ok {
			return item{}, false
		}
		m, j, ok := s.number(i + 1)
		if !ok || m < 1 || m > 12 {
			return item{}, false
		}
		y, j := s.yearAfter(j, "năm", "/", "-")
		return item{kind: kDay, lang: vi, day: day{y: y, m: m}, to: j}, true
	}
	if s.is(i, "quý", "quí") {
		roman := map[string]int{"i": 1, "ii": 2, "iii": 3, "iv": 4}
		q, j, ok := s.number(i + 1)
		if !ok && i+1 < len(s.toks) {
			q, j = roman[s.toks[i+1].text], i+2
		}
		if q < 1 || q > 4 {
			return item{}, false
		}
		return item{kind: kPeriod, lang: vi, period: period{unit: quarter, n: q}, to: j}, true
	}
	if s.is(i, "năm") {
		if y, ok := s.digits(i+1, 4, 4); ok && y >= 1000 {
			return item{kind: kPeriod, lang: vi, period: period{unit: year, n: y}, to: i + 2}, true
		}
		return item{}, false
	}

	j, marked, mung := i, false, false
	if s.is(j, "ngày") {
		j, marked = j+1, true
	}
	if s.is(j, "mùng", "mồng") {
		j, marked, mung = j+1, true, true
	}
	d, j, ok := s.number(j)
	if !ok || d < 1 || d > 31 {
		return item{}, false
	}
	if s.is(j, "tháng") {
		m, k, ok := s.number(j + 1)
		asciiNext := ok && s.toks[j+1].text == "sau" // "3 thang sau": three months later
		_, _, unitEnd, isLength := lookup(s, units, k)
		if isLength {
			// "2 tháng 10 ngày" is a length; "24 tháng 12 năm 2026" is not.
			_, _, isLabel := s.number(unitEnd)
			_, yearLabel := s.digits(unitEnd, 4, 4)
			isLength = !isLabel && !yearLabel && !s.is(unitEnd, "nay", "sau", "tới", "trước", "ngoái", "này")
		}
		if ok && m >= 1 && m <= 12 && !asciiNext && !isLength {
			y, k := s.yearAfter(k, "năm", "/", ",", "-")
			if (y > 0 && !validDate(y, m, d)) || !possibleDay(m, d) {
				return item{kind: kBadDate, lang: vi, to: k}, true
			}
			return item{kind: kDay, lang: vi, day: day{y: y, m: m, d: d, mung: mung}, to: k}, true
		}
	}
	if !marked || s.is(j, "/", ":", "h", "g", "giờ", ".") || (s.is(j, "-") && s.glued(j) && s.numericAfter(i, j)) {
		return item{}, false
	}
	return item{kind: kDay, lang: vi, day: day{d: d, mung: mung}, to: j}, true
}

// numericAfter reports whether "ngày 24-12" continues as a numeric date.
func (s *scanner) numericAfter(i, sep int) bool {
	_, ok := s.numericDate(sep - 1)
	return ok && sep-1 > i
}

func (s *scanner) ordinal(i int) (int, int, bool) {
	d, ok := s.digits(i, 1, 2)
	if !ok || !s.glued(i+1) || !s.is(i+1, "st", "nd", "rd", "th") {
		return 0, i, false
	}
	return d, i + 2, d >= 1 && d <= 31
}

func (s *scanner) monthName(i int) (int, int, bool) {
	m, _, j, ok := lookup(s, months, i)
	if ok && s.is(j, ".") && s.glued(j) {
		j++
	}
	return m, j, ok
}

func (s *scanner) englishDate(i int) (item, bool) {
	if !s.en {
		return item{}, false
	}
	make := func(y, m, d, to int) (item, bool) {
		if (d > 0 && y > 0 && !validDate(y, m, d)) || (d > 0 && !possibleDay(m, d)) {
			return item{kind: kBadDate, lang: en, to: to}, true
		}
		return item{kind: kDay, lang: en, day: day{y: y, m: m, d: d}, to: to}, true
	}
	if s.is(i, "q") && s.glued(i+1) {
		if q, ok := s.digits(i+1, 1, 1); ok && q >= 1 && q <= 4 {
			return item{kind: kPeriod, period: period{unit: quarter, n: q}, to: i + 2}, true
		}
	}
	if m, j, ok := s.monthName(i); ok {
		d, k, isDay := s.ordinal(j)
		if !isDay {
			if n, ok := s.digits(j, 1, 2); ok && n >= 1 && n <= 31 && !s.startsClock(j) {
				d, k, isDay = n, j+1, true
			}
		}
		if isDay {
			y, k := s.yearAfter(k, ",")
			return make(y, m, d, k)
		}
		y, k := s.yearAfter(j, ",", "of")
		if y == 0 && weakNames[s.toks[i].text] && !s.dateNeighbours(i, j) {
			return item{}, false
		}
		return make(y, m, 0, k)
	}
	d, j, isOrdinal := s.ordinal(i)
	if !isOrdinal {
		n, ok := s.digits(i, 1, 2)
		if !ok || n < 1 || n > 31 {
			return item{}, false
		}
		d, j = n, i+1
	}
	k := j
	if s.is(k, "of", "-") {
		k++
	}
	if m, k, ok := s.monthName(k); ok {
		y, k := s.yearAfter(k, ",", "-")
		return make(y, m, d, k)
	}
	if isOrdinal {
		return item{kind: kDay, lang: en, day: day{d: d}, to: j}, true
	}
	return item{}, false
}

func (s *scanner) startsClock(i int) bool {
	_, ok := s.time(i)
	return ok
}

// dateNeighbours accepts words like "may" or "sat" only when both sides look like a date.
func (s *scanner) dateNeighbours(from, to int) bool {
	fine := func(i int) bool {
		if i < 0 || i >= len(s.toks) || s.toks[i].num >= 0 || s.toks[i].symbol() {
			return true
		}
		if _, _, _, ok := lookup(s, weekdays, i); ok {
			return true
		}
		if _, _, _, ok := lookup(s, months, i); ok {
			return true
		}
		if _, _, _, ok := lookup(s, dayparts, i); ok {
			return true
		}
		return s.is(i, "next", "this", "last", "on", "in", "at", "from", "of", "early", "mid", "late", "coming",
			"between", "and", "to", "until", "till", "noon", "midnight", "am", "pm")
	}
	// "sat to ..." still needs something date-like after "to".
	return fine(from-1) && fine(to) && (!s.is(to, "to", "on", "in", "at", "of", "and") || fine(to+1))
}

func (s *scanner) quantity(i int) (val float64, next int, ok bool) {
	if s.is(i, "nửa") && s.vi {
		return 0.5, i + 1, true
	}
	if s.en && s.is(i, "half") {
		if s.is(i+1, "a", "an") {
			i++
		}
		return 0.5, i + 1, true
	}
	if s.en && s.is(i, "a", "an") {
		if s.is(i+1, "couple") {
			if s.is(i+2, "of") {
				return 2, i + 3, true
			}
			return 2, i + 2, true
		}
		return 1, i + 1, true
	}
	n, j, ok := s.number(i)
	if !ok {
		if n, ok = s.digits(i, 3, 4); !ok {
			return 0, i, false
		}
		j = i + 1
	}
	val = float64(n)
	if s.toks[i].num >= 0 && s.is(j, ".", ",") && s.glued(j) && s.glued(j+1) {
		if f, ok := s.digits(j+1, 1, 2); ok {
			div := 10.0
			if s.toks[j+1].digits == 2 {
				div = 100
			}
			return val + float64(f)/div, j + 2, true
		}
	}
	if s.en && s.is(j, "and") && s.is(j+1, "a") && s.is(j+2, "half") {
		return val + 0.5, j + 3, true
	}
	return val, j, true
}

func (sp *span) add(v float64, u unit) {
	whole := int(v)
	frac := v - float64(whole)
	switch u {
	case uYear:
		sp.years += whole
		sp.months += int(frac*12 + 0.5)
	case uMonth:
		sp.months += whole
		sp.days += int(frac*30 + 0.5)
	case uWeek:
		sp.days += 7 * whole
		sp.days += int(frac * 7)
		sp.seconds += int64((frac*7-float64(int(frac*7)))*86400 + 0.5)
	case uDay:
		sp.days += whole
		sp.seconds += int64(frac*86400 + 0.5)
	case uHour:
		sp.seconds += int64(v*3600 + 0.5)
	case uMinute:
		sp.seconds += int64(v*60 + 0.5)
	case uSecond:
		sp.seconds += int64(v + 0.5)
	}
	if frac > 0 && u > uSecond {
		u--
	}
	sp.gran = min(sp.gran, u)
}

func (s *scanner) duration(i int) (item, bool) {
	dir, lang, j, prefixed := lookup(s, durationPrefix, i)
	sp := span{gran: uYear, weeksOnly: true}
	clocky := false
	last := uYear + 1
	count := 0
	for {
		k := j
		if count > 0 && s.is(k, "and", "và", ",") {
			k++
		}
		v, k, ok := s.quantity(k)
		if !ok || v == 0 && count > 0 {
			break
		}
		w, l, next, ok := lookup(s, units, k)
		if !ok || w.u >= last || (w.letters && (s.toks[k-1].num < 0 || !s.glued(k))) {
			break
		}
		if w.u == uMonth && l == vi && s.viMonthDay(next) && !prefixed {
			break
		}
		if w.u == uDay && l == vi && s.is(next, "mai", "kia", "mốt", "nay") {
			break // "9 ngày mai" is 9 o'clock tomorrow
		}
		if count == 0 {
			clocky = w.clocky
		} else if w.u != uMinute || l == en {
			clocky = false
		}
		sp.add(v, w.u)
		sp.weeksOnly = sp.weeksOnly && w.u == uWeek && v == float64(int(v))
		last, j = w.u, next
		count++
		if l != "" {
			lang = l
		}
		if s.is(j, "rưỡi") {
			sp.add(0.5, w.u)
			sp.weeksOnly = false
			j++
			if w.clocky {
				break
			}
		} else if s.is(j, "and") && s.is(j+1, "a") && s.is(j+2, "half") {
			sp.add(0.5, w.u)
			sp.weeksOnly = false
			j += 3
		} else if w.u == uHour && l == vi && !w.clocky {
			// "2 tiếng 30"
			if m, ok := s.digits(j, 2, 2); ok && m < 60 && !s.unitOrDateAfter(j+1) {
				sp.add(float64(m), uMinute)
				j++
			}
		}
	}
	if count == 0 {
		return item{}, false
	}
	suffixed := false
	if d, l, k, ok := lookup(s, durationSuffix, j); ok && !(d == windowAhead && s.startsSomething(k)) &&
		!(clocky && d == windowAhead && s.is(j, "tới") && s.toks[j].ascii) { // "3h toi" is 3 in the evening
		dir, j, suffixed = d, k, true
		if l != "" {
			lang = l
		}
	}
	if clocky {
		_, _, _, partOfDay := lookup(s, dayparts, j)
		hintedClock := s.is(i, "khoảng") || partOfDay
		onlyEnglish := s.en && !s.vi
		if hintedClock || (!prefixed && !suffixed && !onlyEnglish) {
			return item{}, false
		}
	}
	sp.dir = dir
	return item{kind: kDuration, lang: lang, span: sp, to: j}, true
}

// viMonthDay reports whether "24 tháng" goes on to name a month.
func (s *scanner) viMonthDay(i int) bool {
	m, j, ok := s.number(i)
	if !ok || m > 12 || s.toks[i].text == "sau" {
		return false
	}
	_, _, _, isUnit := lookup(s, units, j)
	return !isUnit
}

func (s *scanner) unitOrDateAfter(i int) bool {
	_, _, _, ok := lookup(s, units, i)
	return ok || s.is(i, "/", "-", ".", "tháng", ":")
}

// startsSomething tells "3 ngày tới" (the next 3 days) from "9h tới 11h" (9 to 11).
func (s *scanner) startsSomething(i int) bool {
	if i >= len(s.toks) {
		return false
	}
	_, _, isNumber := s.number(i)
	return isNumber || s.is(i, "thứ", "ngày", "chủ", "tháng", "mai", "hết")
}

func (s *scanner) meridiem(i int) (meridiem, int) {
	// "3pm" is common in Vietnamese text too, so this ignores the locale.
	if i >= len(s.toks) {
		return unknownMeridiem, i
	}
	switch s.toks[i].text {
	case "am":
		return am, i + 1
	case "pm":
		return pm, i + 1
	case "a", "p":
		if s.is(i+1, ".") && s.is(i+2, "m") && s.glued(i+2) {
			m, j := am, i+3
			if s.toks[i].text == "p" {
				m = pm
			}
			if s.is(j, ".") && s.glued(j) {
				j++
			}
			return m, j
		}
	}
	return unknownMeridiem, i
}

func (s *scanner) time(i int) (item, bool) {
	done := func(c clock, lang string, to int) (item, bool) {
		if c.h > 24 || (c.h == 24 && c.m > 0) || c.m > 59 || c.s > 59 {
			return item{}, false
		}
		if c.mer == unknownMeridiem && (c.h == 0 || c.h > 12) {
			c.mer = clock24
		}
		if (c.mer == am || c.mer == pm) && (c.h == 0 || c.h > 12) {
			c.mer = clock24 // "15:30pm"
		}
		return item{kind: kClock, lang: lang, clock: c, to: to}, true
	}
	if s.en {
		switch {
		case s.is(i, "noon", "midday"):
			return done(clock{h: 12, mer: pm, gran: "hour"}, en, i+1)
		case s.is(i, "midnight"):
			return item{kind: kClock, lang: en, clock: clock{h: 24, mer: clock24, gran: "hour", midnight: true}, to: i + 1}, true
		}
		past := map[string]int{"half": 30, "quarter": 15}
		if i < len(s.toks) && past[s.toks[i].text] > 0 && s.is(i+1, "past", "to") {
			if h, j, ok := s.number(i + 2); ok && h >= 1 && h <= 12 {
				c := clock{h: h, m: past[s.toks[i].text], gran: "minute"}
				if s.is(i+1, "to") {
					c.h, c.m = (h+10)%12+1, 60-c.m
				}
				c.mer, j = s.meridiem(j)
				return done(c, en, j)
			}
		}
	}
	if s.vi && s.is(i, "nửa") && s.is(i+1, "đêm") {
		return item{kind: kClock, lang: vi, clock: clock{h: 24, mer: clock24, gran: "hour", midnight: true}, to: i + 2}, true
	}
	if s.vi && s.is(i, "giữa") && s.is(i+1, "trưa") {
		return done(clock{h: 12, mer: pm, gran: "hour"}, vi, i+2)
	}

	h, j, ok := s.number(i)
	if !ok || h > 24 {
		return item{}, false
	}
	c := clock{h: h, gran: "hour"}
	lang := ""
	if s.toks[i].digits == 2 && h < 10 {
		c.mer = clock24 // "03:30"
	}
	withMeridiem := func(j int) (item, bool) {
		if m, k := s.meridiem(j); m != unknownMeridiem {
			c.mer, j = m, k
		}
		return done(c, lang, j)
	}
	minutes := func(k int) bool {
		m, ok := s.digits(k, 2, 2)
		if ok {
			c.m, c.gran = m, "minute"
		}
		return ok && m < 60
	}

	switch {
	case s.is(j, ":") && s.glued(j) && s.glued(j+1):
		if !minutes(j + 1) {
			return item{}, false
		}
		j += 2
		if s.is(j, ":") && s.glued(j) {
			if sec, ok := s.digits(j+1, 2, 2); ok {
				c.s, c.gran = sec, "second"
				j += 2
			}
		}
		return withMeridiem(j)

	case s.is(j, ".") && s.glued(j) && s.glued(j+1):
		// "3.30pm"; without am/pm it is just a decimal
		if m, _ := s.meridiem(j + 2); m == unknownMeridiem || !minutes(j+1) {
			return item{}, false
		}
		return withMeridiem(j + 2)

	case s.is(j, "h", "g") || (s.vi && s.is(j, "giờ")):
		if s.is(j, "g") {
			if _, ok := s.digits(j+1, 2, 2); !ok || !s.glued(j+1) {
				return item{}, false
			}
		}
		if s.is(j, "giờ") {
			lang = vi
		}
		c.gran = "hour"
		j++
		switch {
		case s.vi && s.is(j, "rưỡi"):
			c.m, c.gran, lang = 30, "minute", vi
			j++
		case s.vi && s.is(j, "kém"):
			m, k, ok := s.number(j + 1)
			if !ok || m < 1 || m > 59 {
				return item{}, false
			}
			c.m, c.gran, lang = 60-m, "minute", vi
			if c.h = h - 1; c.h == 0 {
				c.h = 12
			}
			if j = k; s.is(j, "phút") {
				j++
			}
		default:
			m, k, ok := s.number(j)
			named := ok && (s.is(k, "phút") || (s.is(k, "p", "ph") && s.glued(k)))
			twoDigits := ok && s.toks[j].digits == 2 && (s.glued(j) || !s.unitOrDateAfter(k))
			word := ok && s.toks[j].num < 0 && !s.unitOrDateAfter(k)
			if word {
				_, _, _, isPeriod := lookup(s, periods, j) // "3 giờ năm sau"
				word = !isPeriod
			}
			if ok && m < 60 && (named || twoDigits || word) {
				c.m, c.gran = m, "minute"
				if j = k; named {
					j++
					lang = vi
					if !s.toks[j-2].glued || s.toks[j-1].matches("phút") {
						c.asSpan = &span{seconds: int64(h*3600 + m*60), gran: uMinute}
					}
				}
			} else if lang == vi {
				c.asSpan = &span{seconds: int64(h * 3600), gran: uHour}
			}
		}
		return withMeridiem(j)

	case s.en && (s.is(j, "oclock") || (s.is(j, "o") && (s.is(j+1, "clock") || s.is(j+2, "clock")))):
		lang = en
		for !s.is(j, "oclock", "clock") {
			j++
		}
		return withMeridiem(j + 1)
	}
	if m, k := s.meridiem(j); m != unknownMeridiem {
		c.mer = m
		return done(c, lang, k)
	}
	return item{}, false
}

func (s *scanner) words(i int) (item, bool) {
	if v, lang, to, ok := lookup(s, daypartDays, i); ok && !(i > 0 && s.is(i, "tối") && s.toks[i].ascii && !s.is(i+1, "qua")) {
		return item{kind: kDaypart, lang: lang, daypart: v.dp, day: day{rel: true, off: v.off}, to: to, weak: true}, true
	}
	if _, lang, to, ok := lookup(s, nowWords, i); ok {
		return item{kind: kNow, lang: lang, to: to}, true
	}
	if v, lang, to, ok := lookup(s, relativeDays, i); ok {
		return item{kind: kDay, lang: lang, day: day{rel: true, off: v}, to: to}, true
	}
	if v, lang, to, ok := lookup(s, periods, i); ok {
		it := item{kind: kPeriod, lang: lang, period: v, to: to}
		if v.unit == month && v.off == 1 && s.toks[i].ascii && s.is(to-1, "sáu") {
			it.altMonth = 6
		}
		return it, true
	}
	if v, lang, to, ok := lookup(s, thirds, i); ok {
		it := item{kind: kThird, lang: lang, third: v, to: to}
		if s.is(to, "-") {
			it.to++ // "mid-December"
		}
		if _, _, isPeriod := s.periodAt(it.to); isPeriod {
			return it, true
		}
		if p, _, next, ok := lookup(s, bareUnits, it.to); ok {
			it.period, it.to, it.weak = p, next, true
			return it, true
		}
	}
	return item{}, false
}

func (s *scanner) periodAt(i int) (item, int, bool) {
	if _, _, to, ok := lookup(s, periods, i); ok {
		return item{}, to, true
	}
	if it, ok := s.vietnameseDate(i); ok && (it.kind == kPeriod || it.day.d == 0) {
		return it, it.to, true
	}
	if it, ok := s.englishDate(i); ok && (it.kind == kPeriod || it.day.d == 0) {
		return it, it.to, true
	}
	if y, ok := s.digits(i, 4, 4); ok && plausibleYear(y) {
		return item{}, i + 1, true
	}
	return item{}, i, false
}

func (s *scanner) weekdayName(i int) (item, bool) {
	ref := weekdayRef{}
	j := i
	if s.en {
		switch {
		case s.is(j, "this") && s.is(j+1, "coming"):
			ref.mod, j = afterWeekday, j+2
		case s.is(j, "this"):
			ref.mod, j = thisWeekday, j+1
		case s.is(j, "next", "nxt"):
			ref.mod, j = nextWeekday, j+1
		case s.is(j, "coming", "upcoming"):
			ref.mod, j = afterWeekday, j+1
		case s.is(j, "last", "past", "previous"):
			ref.mod, j = lastWeekday, j+1
		}
	}
	d, lang, k, ok := lookup(s, weekdays, j)
	if s.vi && ref.mod == bareWeekday && (s.is(j, "thứ") || (s.is(j, "t") && s.glued(j+1))) {
		// Checked even when the table matched: "thu 2" is Monday, though "thu" alone is Thursday.
		if n, isNum := s.digits(j+1, 1, 1); isNum && n >= 2 && n <= 7 && !s.startsClock(j+1) {
			d, lang, k, ok = time.Weekday(n-1), vi, j+2, true
		}
	}
	if !ok || (lang == en && ref.mod != bareWeekday && weakNames[s.toks[j].text] && !s.dateNeighbours(i, k)) {
		return item{}, false
	}
	if lang == en && ref.mod == bareWeekday && weakNames[s.toks[j].text] && !s.dateNeighbours(j, k) {
		return item{}, false
	}
	ref.d = d
	if lang == en && s.is(k, ".") && s.glued(k) && k+1 < len(s.toks) {
		k++ // "Fri. 3pm"
	}
	if lang == vi && !s.startsSomething(k+1) {
		switch {
		case s.is(k, "này"):
			ref.mod, k = thisWeekday, k+1
		case s.is(k, "tới") && !(s.toks[k].ascii && s.is(k+1, "nay")), s.is(k, "sau"):
			ref.mod, k = afterWeekday, k+1
		case s.is(k, "trước", "qua"):
			ref.mod, k = lastWeekday, k+1
		case s.is(k, "vừa") && s.is(k+1, "rồi", "qua"):
			ref.mod, k = lastWeekday, k+2
		}
	}
	return item{kind: kWeekday, lang: lang, weekday: ref, to: k}, true
}

func (s *scanner) connectorOrDaypart(i int) (item, bool) {
	c, lang, to, isConn := lookup(s, connectors, i)
	dp, dpLang, dpTo, isDaypart := lookup(s, dayparts, i)
	// Without accents "toi" is both "to" (tới) and "evening" (tối): "toi mai" is an evening.
	_, _, _, beforeDay := lookup(s, relativeDays, i+1)
	if isConn && (!isDaypart || (s.startsSomething(to) && !beforeDay)) {
		return item{kind: kConnector, conn: c, lang: lang, to: to}, true
	}
	if !isDaypart {
		return item{}, false
	}
	if s.toks[i].text == "toi" {
		// Without accents "toi" is also "I". Want a time before it or a day after it.
		_, _, _, dayAfter := lookup(s, relativeDays, i+1)
		_, _, _, weekdayAfter := lookup(s, weekdays, i+1)
		timeBefore := i > 0 && (s.toks[i-1].num >= 0 || s.is(i-1, "h", "giờ", "rưỡi", "phút", "buổi"))
		if !dayAfter && !weekdayAfter && !timeBefore && !s.is(i+1, "thứ", "ngày") && len(s.toks) > 1 {
			return item{}, false
		}
	}
	return item{kind: kDaypart, daypart: dp, lang: dpLang, to: dpTo}, true
}

func plausibleYear(y int) bool { return y >= 1900 && y < 2200 }

func (s *scanner) rest(i int) (item, bool) {
	if _, _, to, ok := lookup(s, fillers, i); ok {
		return item{kind: kFiller, to: to}, true
	}
	if y, ok := s.digits(i, 4, 4); ok && plausibleYear(y) {
		return item{kind: kPeriod, period: period{unit: year, n: y}, weak: true, to: i + 1}, true
	}
	if n, to, ok := s.number(i); ok {
		if n >= 1 && n <= 24 && s.is(i-1, "at", "@", "lúc") && s.endsPhrase(to) {
			c := clock{h: n, gran: "hour"}
			if n > 12 {
				c.mer = clock24
			}
			return item{kind: kClock, clock: c, to: to}, true // "tomorrow at 3"
		}
		return item{kind: kNumber, num: n, to: to}, true
	}
	return item{}, false
}

// endsPhrase keeps "at 3" from reading "at 3 places" as a time.
func (s *scanner) endsPhrase(i int) bool {
	if i >= len(s.toks) || (s.toks[i].symbol() && !s.glued(i+1)) {
		return true
	}
	_, _, _, isDay := lookup(s, relativeDays, i)
	_, _, _, isPart := lookup(s, dayparts, i)
	_, isWeekday := s.weekdayName(i)
	return isDay || isPart || isWeekday || s.is(i, "on", "ngày", "in", "to", "-")
}
