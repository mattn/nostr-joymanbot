package main

import (
	"context"
	"flag"
	"fmt"
	"math"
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

const name = "nostr-joymanbot"

const version = "0.0.5"

var revision = "HEAD"

// recentCount is how many of the bot's own posts are checked not to post the
// same text again. 24 is one day.
const recentCount = 24

// fixed is posted when no rhyme can be made.
const fixed = "ヒウィゴー カモン"

// generator makes rhymes out of the words and topics found on the timeline.
type generator struct {
	words   []word
	topics  []topic
	pool    *pool
	people  []person
	recent  map[string]bool // texts the bot posted recently
	verbose bool
}

// fresh drops candidates the bot posted recently, not to repeat itself.
func (g *generator) fresh(cs []candidate) []candidate {
	var out []candidate
	for _, c := range cs {
		if !g.recent[c.text] {
			out = append(out, c)
		}
	}
	return out
}

func (g *generator) show(a, b word, score int) {
	if !g.verbose {
		return
	}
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

// candidate is a rhyme line that can be posted. A longer rhyme sounds
// better, so longer candidates are picked more often.
type candidate struct {
	text  string
	beats int // number of morae per rhyming pair
	show  func()
}

// pickLonger picks a candidate at random, doubling the weight for each
// extra mora. Short ones still come up sometimes.
func pickLonger(cs []candidate) (string, bool) {
	if len(cs) == 0 {
		return "", false
	}
	minBeats := cs[0].beats
	for _, c := range cs {
		minBeats = min(minBeats, c.beats)
	}
	weight := func(c candidate) float64 { return math.Exp2(float64(c.beats - minBeats)) }
	total := 0.0
	for _, c := range cs {
		total += weight(c)
	}
	r := rand.Float64() * total
	best := cs[len(cs)-1]
	for _, c := range cs {
		if r -= weight(c); r < 0 {
			best = c
			break
		}
	}
	best.show()
	return best.text, true
}

// single makes "X Y" like マンチカン　大食漢.
func (g *generator) single() (string, bool) {
	var cs []candidate
	for _, i := range rand.Perm(len(g.words)) {
		w := g.words[i]
		b, score, ok := g.pool.partner(w, map[string]bool{}, false)
		// a single line needs a strong rhyme
		if !ok || score < 64 {
			continue
		}
		cs = append(cs, candidate{
			text:  w.surface + "　" + b.surface,
			beats: len(w.morae) + len(b.morae),
			show:  func() { g.show(w, b, score) },
		})
	}
	return pickLonger(g.fresh(cs))
}

// couplet makes "XはA YはB" like 運動は大事　板東は英二. A famous person split
// into "姓は名" makes the best second half, so try that first. Keep the
// rhythm (|X|=|Y|, |A|=|B|) and give it up only when no topic can make it.
func (g *generator) couplet() (string, bool) {
	used := map[string]bool{}
	order := rand.Perm(len(g.topics))
	passes := []struct{ person, sameBeats bool }{
		{true, true}, {false, true}, {true, false}, {false, false},
	}
	for _, pass := range passes {
		var cs []candidate
		for _, i := range order {
			tp := g.topics[i]
			var y, b word
			var s1, s2 int
			if pass.person {
				who, score, ok := personFor(g.people, tp, used, pass.sameBeats)
				if !ok {
					continue
				}
				y, b, s1, s2 = who.sei, who.mei, score, score
			} else {
				// each half of a couplet needs a decent rhyme too
				var ok bool
				if y, s1, ok = g.pool.partner(tp.subj, used, pass.sameBeats); !ok || s1 < 49 {
					continue
				}
				if b, s2, ok = g.pool.partner(tp.pred, map[string]bool{y.surface: true}, pass.sameBeats); !ok || s2 < 49 {
					continue
				}
			}
			cs = append(cs, candidate{
				text: fmt.Sprintf("%s%s%s　%s%s%s",
					tp.subj.surface, tp.particle, tp.pred.surface, y.surface, tp.particle, b.surface),
				// two rhyming pairs: X/Y and A/B
				beats: (len(tp.subj.morae) + len(tp.pred.morae) + len(y.morae) + len(b.morae)) / 2,
				show: func() {
					g.show(tp.subj, y, s1)
					g.show(tp.pred, b, s2)
				},
			})
		}
		// a better pass wins over a longer line of a worse pass
		if s, ok := pickLonger(g.fresh(cs)); ok {
			return s, true
		}
	}
	return "", false
}

func main() {
	var (
		relayList = flag.String("relays", "wss://yabu.me,wss://relay-jp.nostr.wirednet.jp", "comma separated relay URLs to read the timeline from")
		limit     = flag.Int("limit", 3000, "number of events to fetch per relay")
		pattern   = flag.String("pattern", "random", "couplet, single, fixed or random (picked 3:2:1)")
		noDict    = flag.Bool("nodict", false, "use only words from the timeline")
		noPeople  = flag.Bool("nopeople", false, "do not use famous people in couplets")
		verbose   = flag.Bool("v", false, "show readings and scores")
		doPost    = flag.Bool("post", false, "post the result to nostr (nsec from $JOYMANBOT_NSEC or -config)")
		postTo    = flag.String("post-relays", "wss://yabu.me,wss://nostr.wine,wss://nostr.compile-error.net,wss://cagliostr.compile-error.net", "comma separated relay URLs to post to")
		config    = flag.String("config", "", "JSON file that has \"nsec\", used when $JOYMANBOT_NSEC is empty")
		showVer   = flag.Bool("version", false, "show version")
	)
	flag.Parse()

	if *showVer {
		fmt.Println(version)
		return
	}

	// one run makes one post of one pattern, picked couplet:single:fixed =
	// 3:2:1. the fixed one is also posted when no rhyme can be made.
	if *pattern == "random" {
		*pattern = []string{"couplet", "couplet", "couplet", "single", "single", "fixed"}[rand.IntN(6)]
	}
	switch *pattern {
	case "fixed", "single", "couplet":
	default:
		fmt.Fprintf(os.Stderr, "unknown pattern: %s\n", *pattern)
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	content := fixed
	if *pattern != "fixed" {
		g, err := newGenerator(ctx, strings.Split(*relayList, ","), *limit, !*noDict, !*noPeople, *verbose)
		if err != nil {
			// no timeline, no rhyme: still post the fixed one
			fmt.Fprintln(os.Stderr, err)
		} else {
			// the bot's own recent posts are on the relays; no need to keep a state
			if sk, err := secretKey(*config); err == nil {
				if pub, err := nostr.GetPublicKey(sk); err == nil {
					g.recent = recentPosts(ctx, strings.Split(*postTo, ","), pub, recentCount)
				}
			}
			// try the picked pattern, then the other one, then give up to fixed
			makers := []func() (string, bool){g.single, g.couplet}
			if *pattern == "couplet" {
				makers[0], makers[1] = makers[1], makers[0]
			}
			for _, make := range makers {
				if s, ok := make(); ok {
					content = s
					break
				}
			}
		}
	}
	fmt.Println(content)

	if *doPost {
		if err := publish(ctx, strings.Split(*postTo, ","), *config, content); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func newGenerator(ctx context.Context, relays []string, limit int, useDict, usePeople, verbose bool) (*generator, error) {
	posts := fetchPosts(ctx, relays, limit)
	if len(posts) == 0 {
		return nil, fmt.Errorf("no Japanese posts found")
	}
	d := ipa.Dict()
	t, err := tokenizer.New(d, tokenizer.OmitBosEos())
	if err != nil {
		return nil, err
	}
	words, topics := extract(t, posts)
	if verbose {
		fmt.Fprintf(os.Stderr, "posts=%d words=%d topics=%d\n", len(posts), len(words), len(topics))
	}

	// partners are nouns only; 感動詞 is for the first half
	var nouns []word
	for _, w := range words {
		if w.class != "感動詞" {
			nouns = append(nouns, w)
		}
	}
	if useDict {
		nouns = append(nouns, dictWords(d)...)
	}
	g := &generator{words: words, topics: topics, pool: newPool(nouns), verbose: verbose}
	if usePeople {
		if g.people, err = loadPeople(); err != nil {
			return nil, err
		}
	}
	return g, nil
}
