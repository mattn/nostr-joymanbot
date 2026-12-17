package main

import (
	"math/rand/v2"
	"strings"
	"unicode"
)

// word is a candidate for one side of a rhyme.
type word struct {
	surface string
	morae   []mora
	class   string // POS sub category, e.g. "固有名詞/地域"
	post    int    // index of the source post, -1 for the dictionary
}

func (w word) fromTimeline() bool { return w.post >= 0 }

// rhymeScore applies the rhyme rules to a pair and returns 0 if it is not
// a Joyman rhyme. See README.md for the rules.
func rhymeScore(a, b word) int {
	x, y := a.morae, b.morae
	// how many trailing beats sound exactly the same
	exact := 0
	for i, j := len(x)-1, len(y)-1; i >= 0 && j >= 0 && x[i].kana == y[j].kana; i, j = i-1, j-1 {
		exact++
	}
	// how many trailing beats share the vowel
	vowel := 0
	for i, j := len(x)-1, len(y)-1; i >= 0 && j >= 0 && x[i].vowel == y[j].vowel; i, j = i-1, j-1 {
		vowel++
	}

	// rule 1: the tail must sound the same. at least two beats exactly
	// (ザメ/ザメ), or the last beat exactly and one more by vowel (ムシ/クシ),
	// or the last beat of two short words (秋/好き).
	short := len(x) <= 2 && len(y) <= 2
	if !(exact >= 2 || (exact >= 1 && vowel >= 2) || (short && exact >= 1)) {
		return 0
	}
	// rule 2: it must not be the same word in disguise
	if isTailOf(x, y) || isTailOf(y, x) {
		return 0 // one is a tail of the other: サメ / ジンベエザメ
	}
	if strings.HasSuffix(a.surface, b.surface) || strings.HasSuffix(b.surface, a.surface) {
		return 0
	}
	if sharesKanji(a.surface, b.surface) {
		return 0 // 限定 / 指定, 京都 / 東京
	}
	// rule 3: the two words must be far from each other
	if a.class == b.class && strings.HasPrefix(a.class, "固有名詞") {
		return 0 // 京都 / 東京 are both places
	}

	score := exact*3 + vowel
	if a.class != b.class {
		score += 2
	}
	if a.post != b.post {
		score += 2
	}
	if !a.fromTimeline() || !b.fromTimeline() {
		score -= 3 // prefer words people actually posted
	}
	return max(score, 1)
}

var unvoiced = func() map[rune]rune {
	m := map[rune]rune{}
	from := []rune("ガギグゲゴザジズゼゾダヂヅデドバビブベボパピプペポ")
	to := []rune("カキクケコサシスセソタチツテトハヒフヘホハヒフヘホ")
	for i := range from {
		m[from[i]] = to[i]
	}
	return m
}()

func devoice(k string) string {
	rs := []rune(k)
	if u, ok := unvoiced[rs[0]]; ok {
		rs[0] = u
	}
	return string(rs)
}

// isTailOf reports whether short is the tail of long, ignoring voicing
// (rendaku turns サメ into ザメ in ジンベエザメ).
func isTailOf(short, long []mora) bool {
	if len(short) > len(long) {
		return false
	}
	off := len(long) - len(short)
	for i := range short {
		if devoice(short[i].kana) != devoice(long[off+i].kana) {
			return false
		}
	}
	return true
}

func sharesKanji(a, b string) bool {
	for _, r := range a {
		if unicode.Is(unicode.Han, r) && strings.ContainsRune(b, r) {
			return true
		}
	}
	return false
}

type pool struct {
	words  []word
	byTail map[string][]int // last mora -> indices into words
}

func newPool(ws []word) *pool {
	p := &pool{words: ws, byTail: map[string][]int{}}
	for i, w := range ws {
		k := w.morae[len(w.morae)-1].kana
		p.byTail[k] = append(p.byTail[k], i)
	}
	return p
}

// partner picks a word that rhymes with w, weighted by score.
// Words in used are skipped. If sameBeats is true, only words with the same
// number of morae as w are picked, to keep the rhythm (しゅつりょくが/はやい
// 5/3 wants 5/3 in the other half too).
func (p *pool) partner(w word, used map[string]bool, sameBeats bool) (word, int, bool) {
	type cand struct {
		w     word
		score int
	}
	var cs []cand
	total := 0
	for _, i := range p.byTail[w.morae[len(w.morae)-1].kana] {
		c := p.words[i]
		if used[c.surface] || c.surface == w.surface {
			continue
		}
		if sameBeats && len(c.morae) != len(w.morae) {
			continue
		}
		if s := rhymeScore(w, c); s > 0 {
			s = s * s
			cs = append(cs, cand{c, s})
			total += s
		}
	}
	if total == 0 {
		return word{}, 0, false
	}
	r := rand.IntN(total)
	for _, c := range cs {
		if r -= c.score; r < 0 {
			return c.w, c.score, true
		}
	}
	return word{}, 0, false
}
