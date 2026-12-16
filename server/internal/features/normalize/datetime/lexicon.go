package datetime

import (
	"sort"
	"strings"
	"time"
)

const (
	vi = "vi"
	en = "en"
)

type phrase[T any] struct {
	words []string
	lang  string
	val   T
}

// table holds phrases, longest first, so "day after tomorrow" wins over "tomorrow".
type table[T any] []phrase[T]

func (t *table[T]) add(lang string, val T, texts ...string) {
	for _, text := range texts {
		*t = append(*t, phrase[T]{strings.Fields(text), lang, val})
	}
}

func (t table[T]) sorted() table[T] {
	sort.SliceStable(t, func(i, j int) bool { return len(t[i].words) > len(t[j].words) })
	return t
}

type daypart int

const (
	noDaypart daypart = iota
	morning
	noon
	afternoon
	evening
	night
)

var relativeDays = func() (t table[int]) {
	t.add(vi, 0, "hôm nay", "bữa nay", "nay", "ngày hôm nay")
	t.add(vi, 1, "ngày mai", "mai", "hôm sau", "ngày hôm sau")
	t.add(vi, 2, "ngày kia", "ngày mốt", "mốt")
	t.add(vi, -1, "hôm qua", "ngày hôm qua", "bữa qua")
	t.add(vi, -2, "hôm kia", "hôm trước nữa", "bữa kia")
	t.add(en, 0, "today", "tod")
	t.add(en, 1, "tomorrow", "tmr", "tmrw", "tomorow", "tommorow", "tommorrow")
	t.add(en, 2, "day after tomorrow", "the day after tomorrow", "overmorrow")
	t.add(en, -1, "yesterday")
	t.add(en, -2, "day before yesterday", "the day before yesterday")
	return t.sorted()
}()

var dayparts = func() (t table[daypart]) {
	t.add(vi, morning, "sáng", "buổi sáng", "sáng sớm")
	t.add(vi, noon, "trưa", "buổi trưa")
	t.add(vi, afternoon, "chiều", "buổi chiều")
	t.add(vi, evening, "tối", "buổi tối")
	t.add(vi, night, "đêm", "khuya", "ban đêm", "đêm khuya")
	t.add(en, morning, "morning", "in the morning")
	t.add(en, afternoon, "afternoon", "in the afternoon")
	t.add(en, evening, "evening", "in the evening")
	t.add(en, night, "night", "at night")
	return t.sorted()
}()

// daypartDay is for single phrases that name both a day and a part of it.
type daypartDay struct {
	dp  daypart
	off int
}

var daypartDays = func() (t table[daypartDay]) {
	t.add(en, daypartDay{evening, 0}, "tonight", "tonite")
	t.add(en, daypartDay{evening, -1}, "last night")
	t.add(en, daypartDay{morning, 0}, "this morning")
	t.add(en, daypartDay{afternoon, 0}, "this afternoon")
	t.add(en, daypartDay{evening, 0}, "this evening")
	t.add(vi, daypartDay{morning, -1}, "sáng qua")
	t.add(vi, daypartDay{noon, -1}, "trưa qua")
	t.add(vi, daypartDay{afternoon, -1}, "chiều qua")
	t.add(vi, daypartDay{evening, -1}, "tối qua")
	t.add(vi, daypartDay{night, -1}, "đêm qua")
	return t.sorted()
}()

var nowWords = func() (t table[bool]) {
	t.add(vi, true, "bây giờ", "ngay bây giờ", "ngay lúc này", "lúc này", "hiện tại")
	t.add(en, true, "now", "right now")
	return t.sorted()
}()

var weekdays = func() (t table[time.Weekday]) {
	names := []struct {
		d     time.Weekday
		words string
	}{
		{time.Monday, "monday mon mondays"},
		{time.Tuesday, "tuesday tue tues"},
		{time.Wednesday, "wednesday wed weds"},
		{time.Thursday, "thursday thu thur thurs"},
		{time.Friday, "friday fri"},
		{time.Saturday, "saturday sat"},
		{time.Sunday, "sunday sun"},
	}
	for _, n := range names {
		for _, w := range strings.Fields(n.words) {
			t.add(en, n.d, w)
		}
	}
	for i, w := range []string{"hai", "ba", "tư", "năm", "sáu", "bảy"} {
		t.add(vi, time.Weekday(i+1), "thứ "+w)
	}
	t.add(vi, time.Saturday, "thứ bẩy")
	t.add(vi, time.Wednesday, "thứ bốn")
	t.add(vi, time.Sunday, "chủ nhật", "chúa nhật", "cn")
	return t.sorted()
}()

var months = func() (t table[int]) {
	for i, w := range []string{
		"january jan", "february feb", "march mar", "april apr", "may", "june jun", "july jul",
		"august aug", "september sep sept", "october oct", "november nov", "december dec",
	} {
		for _, n := range strings.Fields(w) {
			t.add(en, i+1, n)
		}
	}
	return t
}()

// Names that are also everyday words. They only count next to other date words.
var weakNames = map[string]bool{"may": true, "march": true, "mar": true, "sat": true, "sun": true, "mon": true, "wed": true}

type periodUnit int

const (
	week periodUnit = iota
	month
	quarter
	year
	weekend
)

type period struct {
	unit periodUnit
	off  int // relative to the reference time, unless n is set
	n    int // month 1-12, quarter 1-4, or a full year
}

var periods = func() (t table[period]) {
	units := []struct {
		u      periodUnit
		vi, en string
	}{{week, "tuần", "week"}, {month, "tháng", "month"}, {quarter, "quý", "quarter"}, {year, "năm", "year"}, {weekend, "cuối tuần", "weekend"}}
	for _, u := range units {
		for off, words := range map[int][]string{
			0:  {"này", "nay"},
			1:  {"sau", "tới", "kế tiếp", "tiếp theo"},
			2:  {"sau nữa", "tới nữa"},
			-1: {"trước", "rồi", "vừa rồi", "vừa qua", "qua", "ngoái"},
			-2: {"trước nữa"},
		} {
			for _, w := range words {
				t.add(vi, period{unit: u.u, off: off}, u.vi+" "+w)
			}
		}
		t.add(en, period{unit: u.u}, "this "+u.en)
		t.add(en, period{unit: u.u, off: 1}, "next "+u.en, "the next "+u.en, "the coming "+u.en)
		t.add(en, period{unit: u.u, off: 2}, u.en+" after next", "the "+u.en+" after next")
		t.add(en, period{unit: u.u, off: -1}, "last "+u.en, "previous "+u.en, "the previous "+u.en)
	}
	t.add(vi, period{unit: quarter, off: 1}, "quí sau", "quí tới")
	t.add(vi, period{unit: quarter}, "quí này")
	t.add(vi, period{unit: weekend}, "cuối tuần")
	t.add(en, period{unit: weekend}, "weekend", "the weekend")
	return t.sorted()
}()

// bareUnits only mean "this one" after a word like "end of".
var bareUnits = func() (t table[period]) {
	t.add(vi, period{unit: week}, "tuần")
	t.add(vi, period{unit: month}, "tháng")
	t.add(vi, period{unit: year}, "năm")
	t.add(vi, period{unit: quarter}, "quý", "quí")
	t.add(en, period{unit: quarter}, "quarter", "the quarter")
	t.add(en, period{unit: week}, "week", "the week")
	t.add(en, period{unit: month}, "month", "the month")
	t.add(en, period{unit: year}, "year", "the year")
	return t.sorted()
}()

type third int

const (
	early third = iota + 1
	middle
	late
)

var thirds = func() (t table[third]) {
	t.add(vi, early, "đầu")
	t.add(vi, middle, "giữa")
	t.add(vi, late, "cuối")
	t.add(en, early, "early", "beginning of", "start of", "the beginning of", "the start of")
	t.add(en, middle, "mid", "middle of", "the middle of")
	t.add(en, late, "late", "end of", "the end of")
	return t.sorted()
}()

type unit int

const (
	uSecond unit = iota
	uMinute
	uHour
	uDay
	uWeek
	uMonth
	uYear
)

type unitWord struct {
	u       unit
	clocky  bool // also used to tell the time: "3 giờ", "3h"
	letters bool // a single letter, only valid right after the digits: "2h", "30m"
}

var units = func() (t table[unitWord]) {
	t.add(vi, unitWord{u: uSecond}, "giây")
	t.add(vi, unitWord{u: uMinute}, "phút")
	t.add(vi, unitWord{u: uHour}, "tiếng", "tiếng đồng hồ")
	t.add(vi, unitWord{u: uHour, clocky: true}, "giờ")
	t.add(vi, unitWord{u: uDay}, "ngày", "hôm")
	t.add(vi, unitWord{u: uWeek}, "tuần")
	t.add(vi, unitWord{u: uMonth}, "tháng")
	t.add(vi, unitWord{u: uYear}, "năm")
	t.add(en, unitWord{u: uSecond}, "second", "seconds", "sec", "secs")
	t.add(en, unitWord{u: uMinute}, "minute", "minutes", "min", "mins")
	t.add(en, unitWord{u: uHour}, "hour", "hours", "hr", "hrs")
	t.add(en, unitWord{u: uDay}, "day", "days")
	t.add(en, unitWord{u: uWeek}, "week", "weeks", "wk", "wks")
	t.add(en, unitWord{u: uMonth}, "month", "months")
	t.add(en, unitWord{u: uYear}, "year", "years", "yr", "yrs")
	t.add("", unitWord{u: uHour, clocky: true, letters: true}, "h")
	t.add(vi, unitWord{u: uMinute, letters: true}, "p")
	t.add(en, unitWord{u: uMinute, letters: true}, "m")
	t.add(en, unitWord{u: uSecond, letters: true}, "s")
	t.add(en, unitWord{u: uDay, letters: true}, "d")
	t.add(en, unitWord{u: uWeek, letters: true}, "w")
	return t.sorted()
}()

type direction int

const (
	plain direction = iota
	ahead
	back
	windowAhead // "next 3 days": from now until then
	windowBack
)

var durationSuffix = func() (t table[direction]) {
	t.add(vi, ahead, "nữa", "sau", "sau nữa", "kể từ bây giờ")
	t.add(vi, back, "trước", "về trước", "trước đây")
	t.add(vi, windowAhead, "tới", "sắp tới", "tiếp theo")
	t.add(vi, windowBack, "qua", "vừa qua", "gần đây")
	t.add(en, ahead, "from now", "later")
	t.add(en, back, "ago", "earlier")
	return t.sorted()
}()

var durationPrefix = func() (t table[direction]) {
	t.add(vi, plain, "trong", "trong vòng", "khoảng")
	t.add(vi, ahead, "sau")
	t.add(en, plain, "for", "within")
	t.add(en, ahead, "in", "after")
	t.add(en, windowAhead, "next", "the next")
	t.add(en, windowBack, "last", "the last", "past", "the past")
	return t.sorted()
}()

type connector int

const (
	rangeStart connector = iota + 1 // "from", "between"
	rangeTo
	rangeAnd // only a range after "between"
)

var connectors = func() (t table[connector]) {
	t.add(vi, rangeStart, "từ", "giữa")
	t.add(vi, rangeTo, "đến", "tới", "cho đến", "cho tới")
	t.add(vi, rangeAnd, "và")
	t.add(en, rangeStart, "from", "between")
	t.add(en, rangeTo, "to", "until", "till", "through", "thru")
	t.add(en, rangeAnd, "and")
	t.add("", rangeTo, "-", "–", "—", "~", "→")
	return t.sorted()
}()

// Words that carry no meaning of their own around a date.
var fillers = func() (t table[bool]) {
	t.add(vi, true, "lúc", "vào", "vào lúc", "vào ngày", "ngày", "hôm", "của", "đúng", "hồi", "khoảng", "tầm", "buổi", "lúc khoảng")
	t.add(en, true, "at", "on", "the", "of", "in", "around", "about", "sharp")
	t.add("", true, ",", ";", ".", "(", ")", "@", "!", "?", "\"", "'", ":", "|")
	return t.sorted()
}()

var lunarWords = func() (t table[bool]) {
	t.add(vi, true, "âm lịch", "âl", "tết", "tháng giêng", "tháng chạp", "rằm")
	t.add(en, true, "lunar", "tet")
	return t.sorted()
}()

var recurringWords = func() (t table[bool]) {
	t.add(vi, true, "mỗi", "hàng ngày", "hằng ngày", "hàng tuần", "hằng tuần", "hàng tháng", "hằng tháng")
	t.add(en, true, "every", "each", "daily", "weekly", "monthly")
	return t.sorted()
}()
