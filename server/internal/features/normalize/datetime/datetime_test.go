package datetime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"

	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
)

func zone(t testing.TB, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// wednesday is the reference time of every test unless it says otherwise.
func wednesday(t testing.TB) normalize.Context {
	loc := zone(t, "Asia/Ho_Chi_Minh")
	return normalize.Context{Reference: time.Date(2026, 12, 16, 17, 0, 0, 0, loc), Location: loc}
}

func run(t testing.TB, input string, c normalize.Context, opts string) normalize.Outcome {
	t.Helper()
	out, err := New().Normalize(context.Background(), normalize.Request{Input: input, Context: c, Options: json.RawMessage(opts)})
	if err != nil {
		t.Fatalf("%q: %v", input, err)
	}
	return out
}

// short renders a result compactly, dropping the +07:00 offset and whole seconds.
func short(v any) string {
	if v == nil {
		return "-"
	}
	r := v.(Result)
	s := strings.TrimSpace(r.Type + " " + r.Start)
	if r.End != "" {
		s += " " + r.End
	}
	if r.Duration != "" {
		s += " " + r.Duration
	}
	return strings.ReplaceAll(s, ":00+07:00", "")
}

func TestPhrases(t *testing.T) {
	tests := []struct{ input, want string }{
		// Every example on the site's playground
		{"thứ 2 tuần sau lúc 3h chiều", "instant 2026-12-21T15:00"},
		{"next Fri 3pm", "instant 2026-12-18T15:00"},
		{"ngày mai", "date 2026-12-17"},
		{"từ 2 đến 4 giờ chiều mai", "range 2026-12-17T14:00 2026-12-17T16:00"},
		{"15h30 thứ 6", "instant 2026-12-18T15:30"},
		{"cuối tháng", "range 2026-12-21 2027-01-01"},
		{"2 tiếng 30 phút", "duration PT2H30M"},

		// Vietnamese times
		{"8h sáng mai", "instant 2026-12-17T08:00"},
		{"sáng mai lúc 8 giờ rưỡi", "instant 2026-12-17T08:30"},
		{"3 giờ kém 15 chiều", "instant 2026-12-17T14:45"},
		{"ba giờ mười lăm chiều", "instant 2026-12-17T15:15"},
		{"hai giờ chiều ngày kia", "instant 2026-12-18T14:00"},
		{"7h tối", "instant 2026-12-16T19:00"},
		{"12h trưa mai", "instant 2026-12-17T12:00"},
		{"12h đêm nay", "instant 2026-12-17T00:00"},
		{"2h đêm nay", "instant 2026-12-17T02:00"},
		{"nửa đêm", "instant 2026-12-17T00:00"},
		{"24h ngày 31/12", "instant 2027-01-01T00:00"},
		{"lúc 9 ngày mai", "instant 2026-12-17T09:00"},

		// Vietnamese dates
		{"ngày 24 tháng 12", "date 2026-12-24"},
		{"ngày hai mươi bốn tháng mười hai", "date 2026-12-24"},
		{"2 tháng 9", "date 2027-09-02"},
		{"ngày 5 tháng sau", "date 2027-01-05"},
		{"hôm qua", "date 2026-12-15"},
		{"thứ 6 tới", "date 2026-12-18"},
		{"thứ 6 tuần trước", "date 2026-12-11"},
		{"thứ năm", "date 2026-12-17"},
		{"chủ nhật tuần này", "date 2026-12-20"},
		{"tháng sau", "range 2027-01-01 2027-02-01"},
		{"tháng sáu", "range 2027-06-01 2027-07-01"},
		{"tháng năm", "range 2027-05-01 2027-06-01"},
		{"năm ngoái", "range 2025-01-01 2026-01-01"},
		{"quý 1 năm 2027", "range 2027-01-01 2027-04-01"},
		{"cuối tuần sau", "range 2026-12-26 2026-12-28"},
		{"tối qua", "range 2026-12-15T18:00 2026-12-16T00:00"},

		// Typed without accents
		{"thu 2 tuan sau luc 3h chieu", "instant 2026-12-21T15:00"},
		{"toi mai 8h", "instant 2026-12-17T20:00"},
		{"chu nhat tuan nay", "date 2026-12-20"},
		{"3 thang sau", "date 2027-03-16"},
		{"thu 3", "date 2026-12-22"},

		// Lengths
		{"nửa tiếng", "duration PT30M"},
		{"1 tiếng rưỡi", "duration PT1H30M"},
		{"2 tháng 10 ngày", "duration P2M10D"},
		{"1 tuần", "duration P1W"},
		{"2h30m", "duration PT2H30M"},
		{"2 and a half hours", "duration PT2H30M"},
		{"1.5 hours", "duration PT1H30M"},
		{"in 3 days", "date 2026-12-19"},
		{"3 ngày nữa", "date 2026-12-19"},
		{"30 phút nữa", "instant 2026-12-16T17:30"},
		{"2 hours ago", "instant 2026-12-16T15:00"},
		{"2 tuần trước", "date 2026-12-02"},
		{"3 ngày nữa lúc 9h sáng", "instant 2026-12-19T09:00"},
		{"a week from Friday", "date 2026-12-25"},
		{"next 3 days", "range 2026-12-16 2026-12-19"},

		// Ranges
		{"từ thứ 2 đến thứ 6", "range 2026-12-21 2026-12-26"},
		{"24-26/12", "range 2026-12-24 2026-12-27"},
		{"28/12 - 3/1", "range 2026-12-28 2027-01-04"},
		{"9h tới 11h sáng mai", "range 2026-12-17T09:00 2026-12-17T11:00"},
		{"10pm-2am", "range 2026-12-16T22:00 2026-12-17T02:00"},
		{"9-5pm", "range 2026-12-17T09:00 2026-12-17T17:00"},
		{"11am-1pm", "range 2026-12-17T11:00 2026-12-17T13:00"},
		{"between 2 and 4pm on Friday", "range 2026-12-18T14:00 2026-12-18T16:00"},
		{"Friday 9am to Monday 5pm", "range 2026-12-18T09:00 2026-12-21T17:00"},
		{"Dec 24-26, 2027", "range 2027-12-24 2027-12-27"},
		{"from now until 9pm", "range 2026-12-16T17:00 2026-12-16T21:00"},
		{"3pm for 2 hours", "range 2026-12-17T15:00 2026-12-17T17:00"},
		{"15h30 - 24/12", "instant 2026-12-24T15:30"}, // a separator, not a range

		// English
		{"tomorrow at 3", "instant 2026-12-17T15:00"},
		{"tonight at 8", "instant 2026-12-16T20:00"},
		{"quarter to 4 pm", "instant 2026-12-17T15:45"},
		{"3:30 p.m. on Dec 24th.", "instant 2026-12-24T15:30"},
		{"12am tomorrow", "instant 2026-12-17T00:00"},
		{"12pm tomorrow", "instant 2026-12-17T12:00"},
		{"last Friday", "date 2026-12-11"},
		{"29/2", "date 2028-02-29"},

		// Machine formats
		{"2026-12-24", "date 2026-12-24"},
		{"2026-12-24T15:30", "instant 2026-12-24T15:30"},
		{"2026-12-24T15:30:00Z", "instant 2026-12-24T22:30"},
		{"2026-12-24 15:30:00+09:00", "instant 2026-12-24T13:30"},
	}
	for _, tt := range tests {
		out := run(t, tt.input, wednesday(t), "")
		if got := short(out.Result); got != tt.want || out.Status != normalize.StatusOK {
			t.Errorf("%q = %s %s, want ok %s", tt.input, out.Status, got, tt.want)
		}
		// Decomposed Unicode must read the same and span the same text.
		nfd := norm.NFD.String(tt.input)
		if got := short(run(t, nfd, wednesday(t), "").Result); got != tt.want {
			t.Errorf("decomposed %q = %s, want %s", tt.input, got, tt.want)
		}
	}
}

func TestUnparsed(t *testing.T) {
	for _, input := range []string{
		"hello world", "0912 345 678", "12 Nguyễn Huệ, Quận 1", "5 triệu", "he sat down", "the sun is bright",
		"I will march on", "we sold 2026 units", "meet at 3 places", "25h", "9:75", "31/2/2027", "Feb 30",
		"mùng 1 tết", "15/1 âm lịch", "!!!",
	} {
		if out := run(t, input, wednesday(t), ""); out.Status != normalize.StatusUnparsed || out.Result != nil || out.Confidence != 0 {
			t.Errorf("%q = %s %s, want unparsed", input, out.Status, short(out.Result))
		}
	}
}

func TestPartialSpans(t *testing.T) {
	tests := []struct {
		input, want string
		spans       []normalize.Span
	}{
		{"họp với anh Nam thứ 6 lúc 3h chiều nhé", "instant 2026-12-18T15:00", []normalize.Span{{Start: 16, End: 34, Text: "thứ 6 lúc 3h chiều"}}},
		{"may I call you tomorrow", "date 2026-12-17", []normalize.Span{{Start: 15, End: 23, Text: "tomorrow"}}},
	}
	for _, tt := range tests {
		out := run(t, tt.input, wednesday(t), "")
		if out.Status != normalize.StatusPartial || short(out.Result) != tt.want {
			t.Errorf("%q = %s %s", tt.input, out.Status, short(out.Result))
		}
		if len(out.Spans) != 1 || out.Spans[0] != tt.spans[0] {
			t.Errorf("%q spans = %+v", tt.input, out.Spans)
		}
	}
}

func TestAlternatives(t *testing.T) {
	tests := []struct{ input, want string }{
		{"3h", "instant 2026-12-17T03:00"},
		{"next Fri 3pm", "instant 2026-12-25T15:00"},
		{"3/4/2027", "date 2027-03-04"},
		{"in 3 days", "duration P3D"},
		{"thang sau", "range 2027-06-01 2027-07-01"},
		{"2 giờ 30 phút", "duration PT2H30M"},
	}
	for _, tt := range tests {
		found := false
		for _, a := range run(t, tt.input, wednesday(t), "").Alternatives {
			found = found || short(a.Result) == tt.want
		}
		if !found {
			t.Errorf("%q has no alternative %s", tt.input, tt.want)
		}
	}
}

func TestContext(t *testing.T) {
	c := wednesday(t)
	c.Country = "US"
	if out := run(t, "3/4/2027", c, ""); short(out.Result) != "date 2027-03-04" || len(out.Alternatives) != 0 {
		t.Errorf("US 3/4/2027 = %s", short(out.Result))
	}
	c.Country = "VN"
	if out := run(t, "3/4/2027", c, ""); short(out.Result) != "date 2027-04-03" || len(out.Alternatives) != 0 {
		t.Errorf("VN 3/4/2027 = %s", short(out.Result))
	}
	c = wednesday(t)
	c.Locales = []string{"en"}
	if out := run(t, "ngày mai", c, ""); out.Status != normalize.StatusUnparsed {
		t.Errorf("Vietnamese with locales [en] = %s", short(out.Result))
	}

	// 2:30 doesn't exist on this day in New York.
	ny := zone(t, "America/New_York")
	c = normalize.Context{Reference: time.Date(2027, 3, 1, 12, 0, 0, 0, ny), Location: ny}
	out := run(t, "March 14 2:30am", c, "")
	if r := out.Result.(Result); r.Start != "2027-03-14T03:30:00-04:00" || len(out.Warnings) != 1 {
		t.Errorf("skipped hour = %s, warnings %q", r.Start, out.Warnings)
	}
}

func TestOptions(t *testing.T) {
	tests := []struct{ input, opts, want string }{
		{"thứ 6", `{"prefer":"past"}`, "date 2026-12-11"},
		{"thứ 6", `{"prefer":"nearest"}`, "date 2026-12-18"},
		{"thứ 2", `{"prefer":"nearest"}`, "date 2026-12-14"},
		{"9am", `{"prefer":"past"}`, "instant 2026-12-16T09:00"},
		{"24/12", `{"prefer":"past"}`, "date 2025-12-24"},
		{"Sunday next week", `{"week_start":"sunday"}`, "date 2026-12-20"},
		{"Sunday next week", `{"week_start":"monday","version":"1"}`, "date 2026-12-27"},
	}
	for _, tt := range tests {
		if got := short(run(t, tt.input, wednesday(t), tt.opts).Result); got != tt.want {
			t.Errorf("%q with %s = %s, want %s", tt.input, tt.opts, got, tt.want)
		}
	}
	for _, opts := range []string{`{"prefer":"soon"}`, `{"week_start":"friday"}`, `{"version":"2"}`, `{"other":1}`, `[]`} {
		_, err := New().Normalize(context.Background(), normalize.Request{Input: "mai", Context: wednesday(t), Options: json.RawMessage(opts)})
		var bad *normalize.OptionsError
		if !errors.As(err, &bad) {
			t.Errorf("options %s: err = %v", opts, err)
		}
	}
}

// Every range word costs a full read of the input, so the tries are capped.
// Run with -bench LongInput to see the worst case.
func BenchmarkLongInput(b *testing.B) {
	c := wednesday(b)
	in := strings.Repeat("1-", 1000)
	for b.Loop() {
		run(b, in, c, "")
	}
}

func BenchmarkNormalize(b *testing.B) {
	c := wednesday(b)
	for b.Loop() {
		run(b, "thứ 2 tuần sau lúc 3h chiều", c, "")
	}
}
