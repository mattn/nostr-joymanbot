package main

import (
	"testing"

	"github.com/ikawaha/kagome-dict/ipa"
	"github.com/ikawaha/kagome/v2/tokenizer"
)

func TestLoadPeople(t *testing.T) {
	ps, err := loadPeople()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) < 100 {
		t.Fatalf("too few people: %d", len(ps))
	}
}

// 運動は大事 on the timeline must be able to become 板東は英二.
func TestBandoEiji(t *testing.T) {
	tk, _ := tokenizer.New(ipa.Dict(), tokenizer.OmitBosEos())
	_, topics := extract(tk, []string{"やっぱり運動は大事だよね"})
	if len(topics) != 1 || topics[0].subj.surface != "運動" || topics[0].pred.surface != "大事" {
		t.Fatalf("topic not found: %+v", topics)
	}
	people, _ := loadPeople()
	for range 1000 {
		p, _, ok := personFor(people, topics[0], map[string]bool{}, true)
		if !ok {
			t.Fatal("no person rhymes with 運動は大事")
		}
		if p.sei.surface == "板東" && p.mei.surface == "英二" {
			return
		}
	}
	t.Fatal("板東英二 was never picked for 運動は大事")
}
