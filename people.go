package main

import (
	_ "embed"
	"fmt"
	"math/rand/v2"
	"strings"
)

//go:embed people.txt
var peopleTxt string

// person is a famous person whose name is split into "姓は名" for the second
// half of a couplet: 運動は大事 / 板東は英二.
type person struct {
	sei, mei word
}

func loadPeople() ([]person, error) {
	var ps []person
	for n, line := range strings.Split(peopleTxt, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 4 {
			return nil, fmt.Errorf("people.txt:%d: want 4 fields: %q", n+1, line)
		}
		sm, ok1 := toMorae(f[2])
		mm, ok2 := toMorae(f[3])
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("people.txt:%d: bad reading: %q", n+1, line)
		}
		ps = append(ps, person{
			sei: word{surface: f[0], morae: sm, class: "固有名詞/人名", post: -1},
			mei: word{surface: f[1], morae: mm, class: "固有名詞/人名", post: -1},
		})
	}
	return ps, nil
}

// personFor finds a person whose 姓 rhymes with the subject and 名 rhymes
// with the predicate of tp. With sameBeats, the number of morae must match
// too (うんどう/だいじ = ばんどう/えいじ).
func personFor(people []person, tp topic, used map[string]bool, sameBeats bool) (person, int, bool) {
	type cand struct {
		p     person
		score int
	}
	var cs []cand
	total := 0
	for _, p := range people {
		if used[p.sei.surface+p.mei.surface] {
			continue
		}
		if sameBeats && (len(p.sei.morae) != len(tp.subj.morae) || len(p.mei.morae) != len(tp.pred.morae)) {
			continue
		}
		s1 := rhymeScore(tp.subj, p.sei)
		s2 := rhymeScore(tp.pred, p.mei)
		if s1 == 0 || s2 == 0 {
			continue
		}
		s := s1 * s2
		cs = append(cs, cand{p, s})
		total += s
	}
	if total == 0 {
		return person{}, 0, false
	}
	r := rand.IntN(total)
	for _, c := range cs {
		if r -= c.score; r < 0 {
			return c.p, c.score, true
		}
	}
	return person{}, 0, false
}
