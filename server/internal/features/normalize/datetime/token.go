package datetime

import (
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// token is a run of letters, a run of digits, or one symbol.
type token struct {
	text       string // NFC, lowercase
	ascii      bool   // typed without diacritics, so it may stand for an accented word
	num        int    // value of a digit run of up to 4 digits, else -1
	digits     int
	start, end int  // code points in the original input
	glued      bool // no whitespace before it
}

func (t token) symbol() bool {
	r := []rune(t.text)
	return len(r) == 1 && !unicode.IsLetter(r[0]) && !unicode.IsDigit(r[0])
}

// tokenize composes the input first (phones often send decomposed Vietnamese)
// while keeping offsets into the text as it was sent.
func tokenize(input string) []token {
	type char struct {
		r          rune
		start, end int
	}
	var chars []char
	pos, consumed := 0, 0
	var it norm.Iter
	it.InitString(norm.NFC, input)
	for !it.Done() {
		seg := []rune(string(it.Next()))
		n := len([]rune(input[consumed:it.Pos()]))
		consumed = it.Pos()
		for i, r := range seg {
			c := char{unicode.ToLower(r), pos, pos + n}
			if n == len(seg) {
				c.start, c.end = pos+i, pos+i+1
			}
			chars = append(chars, c)
		}
		pos += n
	}

	class := func(r rune) int {
		switch {
		case unicode.IsSpace(r):
			return 0
		case r >= '0' && r <= '9':
			return 1
		case unicode.IsLetter(r) || unicode.Is(unicode.Mn, r):
			return 2
		}
		return 3
	}
	var out []token
	for i := 0; i < len(chars); {
		k := class(chars[i].r)
		j := i + 1
		for k < 3 && j < len(chars) && class(chars[j].r) == k {
			j++
		}
		if k != 0 {
			var b strings.Builder
			ascii := true
			for _, c := range chars[i:j] {
				b.WriteRune(c.r)
				ascii = ascii && c.r < 128
			}
			t := token{text: b.String(), ascii: ascii, num: -1, start: chars[i].start, end: chars[j-1].end}
			t.glued = i > 0 && class(chars[i-1].r) != 0
			if k == 1 {
				t.digits = j - i
				if t.digits <= 4 {
					t.num, _ = strconv.Atoi(t.text)
				}
			}
			out = append(out, t)
		}
		i = j
	}
	return out
}

var foldCache sync.Map

// fold strips Vietnamese diacritics. It is only called with words from this package.
func fold(s string) string {
	if v, ok := foldCache.Load(s); ok {
		return v.(string)
	}
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case r == 'đ':
			b.WriteRune('d')
		case !unicode.Is(unicode.Mn, r):
			b.WriteRune(r)
		}
	}
	foldCache.Store(s, b.String())
	return b.String()
}

// matches reports whether the token is the word, or the word typed without diacritics.
func (t token) matches(word string) bool {
	return t.text == word || (t.ascii && t.text == fold(word))
}
