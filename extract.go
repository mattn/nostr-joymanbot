package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ikawaha/kagome-dict/dict"
	"github.com/ikawaha/kagome/v2/tokenizer"
)

var reNoise = regexp.MustCompile(`(?i)(https?://\S+|nostr:\S+|#\S+|:[a-z0-9_]+:)`)

// topic is a "XはA" found in a post, the first half of a couplet
// like 運動は大事 / 板東は英二.
type topic struct {
	subj, pred word
	particle   string
}

// netReading is how words are read on the timeline, not in the dictionary.
// The dictionary reads 笑 as a name (エミ), but people read it as わら.
var netReading = map[string]string{
	"笑": "ワラ",
	"草": "クサ",
	"乙": "オツ",
	"垢": "アカ",
	"鯖": "サバ",
}

func readingOf(tok tokenizer.Token) ([]mora, bool) {
	if r, ok := netReading[tok.Surface]; ok {
		return toMorae(r)
	}
	r, ok := tok.Reading()
	if !ok || r == "" || r == "*" {
		// unknown words: katakana/hiragana surfaces read as they are
		if r, ok = toKatakana(tok.Surface); !ok {
			return nil, false
		}
	}
	return toMorae(r)
}

func isHeadNoun(f []string) bool {
	if len(f) < 2 || f[0] != "名詞" {
		return false
	}
	switch f[1] {
	case "一般", "固有名詞", "サ変接続", "形容動詞語幹":
		return true
	}
	return false
}

func classOf(f []string) string {
	if f[1] == "固有名詞" && len(f) > 2 {
		return f[1] + "/" + f[2]
	}
	return f[1]
}

// nounPhrase reads a run of nouns starting at toks[i] (e.g. カスタム+絵文字,
// オリゴ+糖). It returns the index after the phrase.
func nounPhrase(toks []tokenizer.Token, i int) (word, int, bool) {
	var w word
	var sb strings.Builder
	j := i
	for ; j < len(toks) && j-i < 4; j++ {
		f := toks[j].Features()
		head := isHeadNoun(f)
		suffix := j > i && len(f) > 1 && f[0] == "名詞" && f[1] == "接尾"
		prefix := j == i && len(f) > 1 && f[0] == "接頭詞" && f[1] == "名詞接続"
		if !head && !suffix && !prefix {
			break
		}
		ms, ok := readingOf(toks[j])
		if !ok {
			return word{}, j + 1, false
		}
		sb.WriteString(toks[j].Surface)
		w.morae = append(w.morae, ms...)
		if head {
			w.class = classOf(f)
			if _, ok := netReading[toks[j].Surface]; ok {
				w.class = "ネット"
			}
		}
	}
	w.surface = sb.String()
	if j == i || w.class == "" {
		return word{}, i + 1, false
	}
	return w, j, true
}

func goodSize(w word, maxMorae int) bool {
	return len(w.morae) >= 2 && len(w.morae) <= maxMorae && utf8.RuneCountInString(w.surface) <= 8
}

// extract collects rhyme words and "XはA" topics from posts.
func extract(t *tokenizer.Tokenizer, posts []string) (words []word, topics []topic) {
	seen := map[string]bool{}
	add := func(w word, post int) {
		if seen[w.surface] || !goodSize(w, 7) {
			return
		}
		seen[w.surface] = true
		w.post = post
		words = append(words, w)
	}
	for pi, post := range posts {
		toks := t.Tokenize(reNoise.ReplaceAllString(post, "\n"))
		for i := 0; i < len(toks); {
			f := toks[i].Features()
			// greetings like ありがとう make a good first half too
			if f[0] == "感動詞" {
				if ms, ok := readingOf(toks[i]); ok && len(ms) >= 3 {
					add(word{surface: toks[i].Surface, morae: ms, class: "感動詞"}, pi)
				}
				i++
				continue
			}
			w, next, ok := nounPhrase(toks, i)
			if !ok {
				i = next
				continue
			}
			add(w, pi)
			if tp, ok := topicAt(toks, w, next); ok {
				tp.subj.post, tp.pred.post = pi, pi
				topics = append(topics, tp)
			}
			i = next
		}
	}
	return words, topics
}

// topicAt checks for "<w>は<pred>" ending there, e.g. 運動は大事(だよね).
func topicAt(toks []tokenizer.Token, subj word, i int) (topic, bool) {
	if i+1 >= len(toks) || !goodSize(subj, 6) {
		return topic{}, false
	}
	p := toks[i]
	if pf := p.Features(); pf[0] != "助詞" || (p.Surface != "は" && p.Surface != "が") {
		return topic{}, false
	}
	var pred word
	next := i + 2
	f := toks[i+1].Features()
	if f[0] == "形容詞" && len(f) > 5 && f[5] == "基本形" {
		ms, ok := readingOf(toks[i+1])
		if !ok {
			return topic{}, false
		}
		pred = word{surface: toks[i+1].Surface, morae: ms, class: "形容詞"}
	} else {
		var ok bool
		if pred, next, ok = nounPhrase(toks, i+1); !ok {
			return topic{}, false
		}
	}
	if !goodSize(pred, 5) || pred.surface == subj.surface {
		return topic{}, false
	}
	// the predicate must end the phrase: 大事だ, 大事。 but not 大事な話
	if next < len(toks) {
		nf := toks[next].Features()
		if nf[0] == "名詞" || toks[next].Surface == "な" || toks[next].Surface == "の" {
			return topic{}, false
		}
	}
	return topic{subj: subj, pred: pred, particle: p.Surface}, true
}

// dictWords picks familiar common nouns from the dictionary, used when the
// timeline has no partner for a word.
func dictWords(d *dict.Dict) []word {
	var ws []word
	seen := map[string]bool{}
	names := d.POSTable.NameList
	for i, pos := range d.POSTable.POSs {
		if len(pos) < 2 || names[pos[0]] != "名詞" || names[pos[1]] != "一般" {
			continue
		}
		c := d.Contents[i]
		surface, reading := c[2], c[3]
		n := utf8.RuneCountInString(surface)
		if n < 2 || n > 6 {
			continue
		}
		katakana := true
		for _, r := range surface {
			if !unicode.In(r, unicode.Katakana) && r != 'ー' {
				katakana = false
			}
			if !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) && r != 'ー' {
				n = 0
			}
		}
		// the cost is low for common words. katakana words (エリンギ,
		// ドブネズミ) are mostly concrete things and work well as punchlines.
		if n == 0 || (!katakana && d.Morphs[i].Weight >= 5000) {
			continue
		}
		ms, ok := toMorae(reading)
		if !ok || len(ms) < 2 || len(ms) > 6 {
			continue
		}
		if seen[surface] {
			continue
		}
		seen[surface] = true
		ws = append(ws, word{surface: surface, morae: ms, class: "一般", post: -1})
	}
	return ws
}
