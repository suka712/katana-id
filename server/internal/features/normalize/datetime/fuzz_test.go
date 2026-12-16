package datetime

import (
	"context"
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
	"time"

	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
)

// check runs one input and verifies what must hold for any input at all.
func check(t *testing.T, input string, ref time.Time, opts string) {
	t.Helper()
	out, err := New().Normalize(context.Background(), normalize.Request{
		Input:   input,
		Context: normalize.Context{Reference: ref, Location: ref.Location()},
		Options: json.RawMessage(opts),
	})
	if err != nil {
		t.Fatalf("%q: %v", input, err)
	}
	if (out.Result == nil) != (out.Status == normalize.StatusUnparsed) {
		t.Fatalf("%q: status %s with result %v", input, out.Status, out.Result)
	}
	if out.Result == nil {
		return
	}
	if err := out.Result.(Result).validate(); err != nil {
		t.Fatalf("%q: %v", input, err)
	}
	if out.Confidence <= 0 || out.Confidence > 1 || len(out.Spans) == 0 {
		t.Fatalf("%q: confidence %v, spans %v", input, out.Confidence, out.Spans)
	}
	runes := []rune(input)
	for _, s := range out.Spans {
		if s.Start < 0 || s.Start >= s.End || s.End > len(runes) || string(runes[s.Start:s.End]) != s.Text {
			t.Fatalf("%q: bad span %+v", input, s)
		}
	}
	for _, a := range out.Alternatives {
		if a.Result == out.Result || a.Confidence > out.Confidence {
			t.Fatalf("%q: bad alternative %+v", input, a)
		}
	}
}

// TestWordSalad shuffles date words together: no panics, no malformed results.
func TestWordSalad(t *testing.T) {
	words := strings.Fields(`thứ 2 3 6 24 12 31 2026 0 99 12345 tuần sau trước tới này nữa qua ngày tháng năm mai hôm nay
		kia sáng trưa chiều tối đêm giờ phút tiếng rưỡi kém h 3h 15h30 9h từ đến giữa và cuối đầu mùng quý thu toi sau thang
		next last this fri monday sat may dec of the at in from to between and 3pm 9am noon midnight half past quarter an a
		hour hours days weeks ago tomorrow tonight weekend month year end mid q1 1st 24/12 3/4/2027 2026-12-24 - / : , . ( now
		khoảng trong for within one hai mười lăm mươi half couple họp hello`)
	rng := rand.New(rand.NewSource(1))
	loc, _ := time.LoadLocation("America/New_York")
	for range 20000 {
		n := 1 + rng.Intn(7)
		picked := make([]string, n)
		for i := range picked {
			picked[i] = words[rng.Intn(len(words))]
		}
		sep := " "
		if rng.Intn(5) == 0 {
			sep = ""
		}
		ref := time.Unix(1_700_000_000+rng.Int63n(200_000_000), 0).In(loc)
		check(t, strings.Join(picked, sep), ref, []string{"", `{"prefer":"past"}`, `{"prefer":"nearest","week_start":"sunday"}`}[rng.Intn(3)])
	}
}

func FuzzNormalize(f *testing.F) {
	for _, s := range []string{"thứ 2 tuần sau lúc 3h chiều", "ngày mai", "2-4pm Fri", "24-26/12", "İ 3h", "\xff 3pm", "２０２６"} {
		f.Add(s)
	}
	ref := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, s string) { check(t, s, ref, "") })
}
