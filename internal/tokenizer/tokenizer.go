package tokenizer

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const MaxQueryTokens = 12

var (
	// SubjectRX matches core subject terms.
	SubjectRX = regexp.MustCompile(`^(语文|数学|英语|物理|化学|生物|政治|历史|地理|科学|道法)$`)
	// BrandRX matches common brand terms.
	BrandRX = regexp.MustCompile(`^(五三天天练|五星学霸|阳光同学|王朝霞|小白鸥|黄冈小状元|实验班|学霸|尖子生|点拨|教材全解|一遍过|必刷题|典中点|识字表|默写能手|木头马|拔尖特训|名校课堂|金考卷|万唯|天利|曲一线|小学教材全解)$`)

	reASCIISplit = regexp.MustCompile(`([a-z]+)([0-9]{4,})|([0-9]{4,})([a-z]+)`)
	reGradeRange = regexp.MustCompile(`([1-9一二三四五六七八九])\s*[-~至到]\s*([1-9一二三四五六七八九])\s*年级`)

	stopWords = map[string]struct{}{
		"的": {}, "了": {}, "和": {}, "版": {},
		"www": {}, "http": {}, "https": {}, "com": {},
		"the": {}, "and": {}, "for": {}, "with": {},
	}

	gradeCN = map[rune]int{
		'1': 1, '2': 2, '3': 3, '4': 4, '5': 5, '6': 6, '7': 7, '8': 8, '9': 9,
		'一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
	}
	cnGradeName = []string{"", "一年级", "二年级", "三年级", "四年级", "五年级", "六年级", "七年级", "八年级", "九年级"}
)

// QueryToken represents one token parsed from a query.
type QueryToken struct {
	Token string
	Slot  int
	Kind  string // "d" dict | "b" bigram | "t" trigram | "a" ascii | "g" grade
}

// Tokenizer holds an optional loaded dictionary for longest-match segmentation.
type Tokenizer struct {
	mu      sync.RWMutex
	dict    map[string]struct{}
	maxWord int
}

// New creates a Tokenizer pre-loaded with optional dict words (one per line).
func New(dictContent string) *Tokenizer {
	t := &Tokenizer{
		dict:    make(map[string]struct{}),
		maxWord: 8,
	}
	t.LoadDict(dictContent)
	return t
}

// LoadDict replaces the active dictionary from newline-delimited dict.txt content.
func (t *Tokenizer) LoadDict(content string) {
	m := make(map[string]struct{}, 2048)
	maxLen := 2
	for _, line := range strings.Split(content, "\n") {
		w := Normalize(strings.TrimSpace(line))
		rc := utf8.RuneCountInString(w)
		if rc >= 2 && rc <= 8 {
			m[w] = struct{}{}
			if rc > maxLen {
				maxLen = rc
			}
		}
	}
	t.mu.Lock()
	t.dict = m
	t.maxWord = maxLen
	t.mu.Unlock()
}

// HasDict reports whether any dictionary words are loaded.
func (t *Tokenizer) HasDict() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.dict) > 0
}

// Normalize applies NFKC normalization, lowercasing, and keeps only CJK + ASCII alphanumeric.
func Normalize(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isCJK(r) || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r)
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

func isJunk(tok string) bool {
	if tok == "" {
		return true
	}
	if _, isStop := stopWords[tok]; isStop {
		return true
	}
	runes := []rune(tok)
	if len(runes) == 1 && isCJK(runes[0]) {
		return true
	}
	if len(runes) == 1 && runes[0] >= 'a' && runes[0] <= 'z' {
		return true
	}
	return false
}

// QueryTokensEx tokenizes a user query.
func (t *Tokenizer) QueryTokensEx(q string) []QueryToken {
	raw := strings.ToLower(norm.NFKC.String(q))
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	t.mu.RLock()
	dict := t.dict
	maxWord := t.maxWord
	t.mu.RUnlock()

	seen := make(map[string]int) // token -> slot
	var out []QueryToken
	nextSlot := 0

	add := func(tok string, slot int, kind string) {
		if isJunk(tok) {
			return
		}
		if prev, exists := seen[tok]; exists {
			if prev == -1 && slot >= 0 {
				seen[tok] = slot
				for i := range out {
					if out[i].Token == tok {
						out[i].Slot = slot
						out[i].Kind = kind
						break
					}
				}
			}
			return
		}
		if len(out) >= MaxQueryTokens {
			return
		}
		seen[tok] = slot
		out = append(out, QueryToken{Token: tok, Slot: slot, Kind: kind})
	}

	// Expand grade ranges like 1-6年级
	for _, m := range reGradeRange.FindAllStringSubmatch(raw, -1) {
		r1, _ := utf8.DecodeRuneInString(m[1])
		r2, _ := utf8.DecodeRuneInString(m[2])
		a, ok1 := gradeCN[r1]
		b, ok2 := gradeCN[r2]
		if ok1 && ok2 && a <= b && a >= 1 && b <= 9 {
			for g := a; g <= b; g++ {
				add(cnGradeName[g], -1, "g")
			}
		}
	}

	// Split normalized text into contiguous CJK runs and ASCII runs.
	var cjkRuns []string
	var asciiRuns []string
	var cur []rune
	curType := 0 // 0 none, 1 cjk, 2 ascii
	flush := func() {
		if len(cur) == 0 {
			return
		}
		if curType == 1 {
			cjkRuns = append(cjkRuns, string(cur))
		} else if curType == 2 {
			asciiRuns = append(asciiRuns, string(cur))
		}
		cur = cur[:0]
		curType = 0
	}
	for _, r := range raw {
		switch {
		case isCJK(r):
			if curType != 1 {
				flush()
				curType = 1
			}
			cur = append(cur, r)
		case isASCIIAlnum(r):
			if curType != 2 {
				flush()
				curType = 2
			}
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()

	// Process ASCII runs with compound splitting (e.g. photoshop2025 -> photoshop2025, photoshop, 2025).
	for _, seg := range asciiRuns {
		if isJunk(seg) {
			continue
		}
		slot := nextSlot
		nextSlot++
		add(seg, slot, "a")
		if m := reASCIISplit.FindStringSubmatch(seg); len(m) > 0 {
			for _, part := range m[1:] {
				if part != "" && !isJunk(part) {
					add(part, -1, "a")
				}
			}
		}
	}

	// Process CJK runs with dict longest-match + 2-gram fallback.
	dictMatched := false
	for _, run := range cjkRuns {
		rs := []rune(run)
		n := len(rs)
		i := 0
		var unmatched []rune
		flushUnmatched := func() {
			if len(unmatched) < 2 {
				unmatched = unmatched[:0]
				return
			}
			for j := 0; j < len(unmatched)-1; j++ {
				bg := string(unmatched[j : j+2])
				if !isJunk(bg) {
					slot := nextSlot
					nextSlot++
					add(bg, slot, "b")
				}
			}
			unmatched = unmatched[:0]
		}
		for i < n {
			matched := ""
			maxTry := maxWord
			if n-i < maxTry {
				maxTry = n - i
			}
			if len(dict) > 0 {
				for l := maxTry; l >= 2; l-- {
					cand := string(rs[i : i+l])
					if _, ok := dict[cand]; ok {
						matched = cand
						break
					}
				}
			}
			if matched != "" {
				flushUnmatched()
				dictMatched = true
				slot := nextSlot
				nextSlot++
				add(matched, slot, "d")
				mrs := []rune(matched)
				if len(mrs) >= 3 {
					for j := 0; j < len(mrs)-1; j++ {
						add(string(mrs[j:j+2]), -1, "b")
					}
				}
				i += len(mrs)
			} else {
				unmatched = append(unmatched, rs[i])
				i++
			}
		}
		flushUnmatched()
	}

	// If dictionary matched nothing, append up to 4 CJK 3-grams as fallback.
	if !dictMatched {
		added := 0
		for _, run := range cjkRuns {
			rs := []rune(run)
			for i := 0; i <= len(rs)-3 && added < 4; i++ {
				tri := string(rs[i : i+3])
				add(tri, -1, "t")
				added++
			}
		}
	}

	return out
}

// YearBoost returns a weight factor for a year.
func YearBoost(year int) float64 {
	switch {
	case year >= 2026:
		return 1.15
	case year == 2025:
		return 1.08
	case year == 2024:
		return 1.0
	case year == 2023:
		return 0.92
	case year > 0 && year < 2023:
		return 0.85
	default:
		return 1.0
	}
}

// BucketForToken returns a token bucket index.
func BucketForToken(token string, buckets int) int {
	if token == "" || buckets <= 0 {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(token)
	return int(r) % buckets
}

// FormatBucket formats a bucket number.
func FormatBucket(bucket, width int) string {
	return strconv.Itoa(1_000_000+bucket)[7-width:]
}

// IDF returns an inverse-document-frequency weight.
func IDF(totalDocs, df int) float64 {
	if totalDocs <= 0 || df < 0 {
		return 1.0
	}
	v := math.Log10(float64(totalDocs+1) / float64(df+1))
	if v < 0.25 {
		return 0.25
	}
	return v
}
