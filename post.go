package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

// secretKey reads the nsec from $JOYMANBOT_NSEC, or from the "nsec" field of
// the JSON config file.
func secretKey(config string) (string, error) {
	nsec := os.Getenv("JOYMANBOT_NSEC")
	if nsec == "" && config != "" {
		b, err := os.ReadFile(config)
		if err != nil {
			return "", err
		}
		var c struct {
			Nsec string `json:"nsec"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			return "", fmt.Errorf("%s: %w", config, err)
		}
		nsec = c.Nsec
	}
	if nsec == "" {
		return "", errors.New("no secret key: set $JOYMANBOT_NSEC or -config")
	}
	if !strings.HasPrefix(nsec, "nsec") {
		return nsec, nil // hex
	}
	_, v, err := nip19.Decode(nsec)
	if err != nil {
		return "", fmt.Errorf("bad nsec: %w", err)
	}
	return v.(string), nil
}

// publish posts content as a kind 1 note. It succeeds if at least one relay
// accepts it.
func publish(ctx context.Context, relays []string, config, content string) error {
	sk, err := secretKey(config)
	if err != nil {
		return err
	}
	pub, err := nostr.GetPublicKey(sk)
	if err != nil {
		return err
	}
	ev := nostr.Event{
		PubKey:    pub,
		CreatedAt: nostr.Now(),
		Kind:      nostr.KindTextNote,
		Tags:      nostr.Tags{},
		Content:   content,
	}
	if err := ev.Sign(sk); err != nil {
		return err
	}
	ok := 0
	for _, url := range relays {
		relay, err := nostr.RelayConnect(ctx, url)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", url, err)
			continue
		}
		if err := relay.Publish(ctx, ev); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", url, err)
		} else {
			ok++
		}
		relay.Close()
	}
	if ok == 0 {
		return errors.New("failed to post to any relay")
	}
	return nil
}

// recentPosts returns the texts of the last n notes by pub.
func recentPosts(ctx context.Context, relays []string, pub string, n int) map[string]bool {
	texts := map[string]bool{}
	for _, url := range relays {
		relay, err := nostr.RelayConnect(ctx, url)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", url, err)
			continue
		}
		evs, err := relay.QuerySync(ctx, nostr.Filter{Kinds: []int{nostr.KindTextNote}, Authors: []string{pub}, Limit: n})
		relay.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", url, err)
			continue
		}
		for _, ev := range evs {
			texts[ev.Content] = true
		}
	}
	return texts
}
