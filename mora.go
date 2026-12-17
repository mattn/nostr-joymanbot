package main

import (
	"strings"
	"unicode"
)

// mora is one beat of Japanese speech. kana is normalized so that two morae
// with the same sound compare equal (e.g. ヅ == ズ, the 2nd beat of トウ and トー).
type mora struct {
	kana  string
	vowel rune // a i u e o, N for ン, Q for ッ
}

var vowelOf = func() map[rune]rune {
	m := map[rune]rune{}
	rows := map[rune]string{
		'a': "アカガサザタダナハバパマヤラワァャヮ",
		'i': "イキギシジチヂニヒビピミリヰィ",
		'u': "ウクグスズツヅヌフブプムユルゥュヴ",
		'e': "エケゲセゼテデネヘベペメレヱェ",
		'o': "オコゴソゾトドノホボポモヨロヲォョ",
	}
	for v, s := range rows {
		for _, r := range s {
			m[r] = v
		}
	}
	m['ン'] = 'N'
	m['ッ'] = 'Q'
	return m
}()

var plainVowel = map[rune]string{'a': "ア", 'i': "イ", 'u': "ウ", 'e': "エ", 'o': "オ"}

var sameSound = map[rune]rune{'ヅ': 'ズ', 'ヂ': 'ジ', 'ヲ': 'オ', 'ヰ': 'イ', 'ヱ': 'エ'}

// toKatakana converts hiragana to katakana. ok is false if s has non-kana runes.
func toKatakana(s string) (string, bool) {
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r >= 'ぁ' && r <= 'ゖ':
			rs[i] = r + 0x60
		case unicode.In(r, unicode.Katakana) || r == 'ー':
		default:
			return "", false
		}
	}
	return string(rs), len(rs) > 0
}

// toMorae splits a katakana reading into morae.
func toMorae(kana string) ([]mora, bool) {
	var ms []mora
	for _, r := range kana {
		if s, ok := sameSound[r]; ok {
			r = s
		}
		switch r {
		case 'ー':
			if len(ms) == 0 {
				return nil, false
			}
			v := ms[len(ms)-1].vowel
			if plainVowel[v] == "" {
				return nil, false
			}
			ms = append(ms, mora{plainVowel[v], v})
		case 'ャ', 'ュ', 'ョ', 'ァ', 'ィ', 'ゥ', 'ェ', 'ォ', 'ヮ':
			// small kana belongs to the previous beat: キ+ャ -> キャ
			if len(ms) == 0 {
				return nil, false
			}
			last := &ms[len(ms)-1]
			last.kana += string(r)
			last.vowel = vowelOf[r]
		default:
			v, ok := vowelOf[r]
			if !ok {
				return nil, false
			}
			// トウ sounds as トー: treat ウ after an o-sound as a long vowel
			if r == 'ウ' && len(ms) > 0 && ms[len(ms)-1].vowel == 'o' {
				ms = append(ms, mora{"オ", 'o'})
				continue
			}
			ms = append(ms, mora{string(r), v})
		}
	}
	return ms, len(ms) > 0
}

func moraeString(ms []mora) string {
	var sb strings.Builder
	for _, m := range ms {
		sb.WriteString(m.kana)
	}
	return sb.String()
}
