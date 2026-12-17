package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ikawaha/kagome-dict/ipa"
	"github.com/ikawaha/kagome/v2/tokenizer"
	"github.com/nbd-wtf/go-nostr"
)

func isJapanese(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

// fetchPosts fetches up to limit text notes per relay. relays cap how many
// events one query returns, so it goes back in time page by page.
func fetchPosts(ctx context.Context, relays []string, limit int) []string {
	const pageSize = 500
	var posts []string
	seen := map[string]bool{}
	for _, url := range relays {
		relay, err := nostr.RelayConnect(ctx, url)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", url, err)
			continue
		}
		var until *nostr.Timestamp
		for got := 0; got < limit; {
			f := nostr.Filter{Kinds: []int{nostr.KindTextNote}, Limit: min(pageSize, limit-got), Until: until}
			evs, err := relay.QuerySync(ctx, f)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", url, err)
				break
			}
			if len(evs) == 0 {
				break
			}
			oldest := evs[0].CreatedAt
			for _, ev := range evs {
				oldest = min(oldest, ev.CreatedAt)
				// skip long posts (mostly bots or articles) and reposted texts
				if seen[ev.ID] || seen[ev.Content] || !isJapanese(ev.Content) || utf8.RuneCountInString(ev.Content) > 200 {
					continue
				}
				seen[ev.ID], seen[ev.Content] = true, true
				posts = append(posts, ev.Content)
			}
			got += len(evs)
			next := oldest - 1
			if until != nil && next >= *until {
				break // no progress
			}
			until = &next
		}
		relay.Close()
	}
	return posts
}

func main() {
	var (
		relayList = flag.String("relays", "wss://yabu.me,wss://relay-jp.nostr.wirednet.jp", "comma separated relay URLs")
		limit     = flag.Int("limit", 3000, "number of events to fetch per relay")
		singles   = flag.Int("lines", 2, "number of single rhyme lines (X Y)")
		couplets  = flag.Int("couplets", 1, "number of couplet lines (XはA YはB)")
		noDict    = flag.Bool("nodict", false, "use only words from the timeline")
		noPeople  = flag.Bool("nopeople", false, "do not use famous people in couplets")
		verbose   = flag.Bool("v", false, "show readings and scores")
	)
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	posts := fetchPosts(ctx, strings.Split(*relayList, ","), *limit)
	if len(posts) == 0 {
		fmt.Fprintln(os.Stderr, "no Japanese posts found")
		os.Exit(1)
	}

	d := ipa.Dict()
	t, err := tokenizer.New(d, tokenizer.OmitBosEos())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	words, topics := extract(t, posts)
	if *verbose {
		fmt.Fprintf(os.Stderr, "posts=%d words=%d topics=%d\n", len(posts), len(words), len(topics))
	}

	// partners are nouns only; 感動詞 is for the first half
	var nouns []word
	for _, w := range words {
		if w.class != "感動詞" {
			nouns = append(nouns, w)
		}
	}
	if !*noDict {
		nouns = append(nouns, dictWords(d)...)
	}
	p := newPool(nouns)

	used := map[string]bool{}
	show := func(a, b word, score int) {
		if *verbose {
			src := func(w word) string {
				if w.fromTimeline() {
					return "TL"
				}
				return "辞書"
			}
			fmt.Fprintf(os.Stderr, "  %s(%s,%d拍,%s) / %s(%s,%d拍,%s) score=%d\n",
				a.surface, moraeString(a.morae), len(a.morae), src(a),
				b.surface, moraeString(b.morae), len(b.morae), src(b), score)
		}
	}

	var lines []string
	rand.Shuffle(len(words), func(i, j int) { words[i], words[j] = words[j], words[i] })
	for _, w := range words {
		if len(lines) >= *singles {
			break
		}
		if used[w.surface] {
			continue
		}
		b, score, ok := p.partner(w, used, false)
		// a single line needs a strong rhyme
		if !ok || score < 64 {
			continue
		}
		used[w.surface], used[b.surface] = true, true
		show(w, b, score)
		lines = append(lines, w.surface+"　"+b.surface)
	}

	// couplets: XはA YはB. a famous person split into "姓は名" makes the best
	// second half (運動は大事 / 板東は英二), so try that first. keep the rhythm
	// (|X|=|Y|, |A|=|B|) and give it up only when no topic can make it.
	var people []person
	if !*noPeople {
		if people, err = loadPeople(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	rand.Shuffle(len(topics), func(i, j int) { topics[i], topics[j] = topics[j], topics[i] })
	n := 0
	passes := []struct{ person, sameBeats bool }{
		{true, true}, {false, true}, {true, false}, {false, false},
	}
	for _, pass := range passes {
		for _, tp := range topics {
			if n >= *couplets {
				break
			}
			if used[tp.subj.surface] || used[tp.pred.surface] {
				continue
			}
			var y, b word
			if pass.person {
				who, score, ok := personFor(people, tp, used, pass.sameBeats)
				if !ok {
					continue
				}
				used[who.sei.surface+who.mei.surface] = true
				y, b = who.sei, who.mei
				show(tp.subj, y, score)
				show(tp.pred, b, score)
			} else {
				// each half of a couplet needs a decent rhyme too
				var s1, s2 int
				var ok bool
				if y, s1, ok = p.partner(tp.subj, used, pass.sameBeats); !ok || s1 < 49 {
					continue
				}
				used[y.surface] = true
				if b, s2, ok = p.partner(tp.pred, used, pass.sameBeats); !ok || s2 < 49 || y.surface == b.surface {
					delete(used, y.surface)
					continue
				}
				used[b.surface] = true
				show(tp.subj, y, s1)
				show(tp.pred, b, s2)
			}
			used[tp.subj.surface], used[tp.pred.surface] = true, true
			lines = append(lines, fmt.Sprintf("%s%s%s　%s%s%s",
				tp.subj.surface, tp.particle, tp.pred.surface, y.surface, tp.particle, b.surface))
			n++
		}
	}

	if len(lines) == 0 {
		fmt.Fprintln(os.Stderr, "no rhymes found. try again later")
		os.Exit(1)
	}
	fmt.Println("ナナナナ〜")
	for _, l := range lines {
		fmt.Println(l)
	}
	fmt.Println("ナナナナ〜")
}
