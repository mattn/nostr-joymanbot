package main

import (
	"testing"

	"github.com/ikawaha/kagome-dict/ipa"
	"github.com/ikawaha/kagome/v2/tokenizer"
)

func mustWord(t *testing.T, tk *tokenizer.Tokenizer, s string, post int) word {
	t.Helper()
	toks := tk.Tokenize(s)
	if f := toks[0].Features(); f[0] == "感動詞" {
		ms, _ := readingOf(toks[0])
		return word{surface: s, morae: ms, class: "感動詞", post: post}
	}
	w, next, ok := nounPhrase(toks, 0)
	if !ok || next != len(toks) {
		t.Fatalf("cannot read %q as a word", s)
	}
	w.post = post
	return w
}

func TestRhymeRules(t *testing.T) {
	tk, _ := tokenizer.New(ipa.Dict(), tokenizer.OmitBosEos())
	// rhymes from Joyman's actual bits must pass
	good := [][2]string{
		{"ありがとう", "オリゴ糖"},
		{"ジンベエザメ", "湯冷め"},
		{"普段着", "エリンギ"},
		{"入れ墨", "ドブネズミ"},
		{"フナムシ", "孤独死"},
		{"大和田獏", "自爆"},
		{"いちょう", "絶好調"},
		{"秋", "好き"},
		{"運動", "板東"},
		{"大事", "英二"},
		{"笑", "腹"}, // 笑 is read as わら on the timeline
	}
	for _, g := range good {
		a, b := mustWord(t, tk, g[0], 0), mustWord(t, tk, g[1], 1)
		if s := rhymeScore(a, b); s == 0 {
			t.Errorf("%s(%s) / %s(%s) should rhyme", g[0], moraeString(a.morae), g[1], moraeString(b.morae))
		}
	}
	// pairs that are not Joyman: same kanji, same category, vowel only, or the same word
	bad := [][2]string{
		{"京都", "東京"},
		{"限定", "指定"},
		{"スカラ", "うわさ"},
		{"バンコク", "ガラパゴス"},
		{"サメ", "ジンベエザメ"},
		{"用意", "絵文字表示"},
		{"趣味", "笑"}, // the dictionary reads 笑 as エミ, but nobody does
	}
	for _, g := range bad {
		a, b := mustWord(t, tk, g[0], 0), mustWord(t, tk, g[1], 1)
		if s := rhymeScore(a, b); s != 0 {
			t.Errorf("%s / %s should not rhyme (score %d)", g[0], g[1], s)
		}
	}
}
