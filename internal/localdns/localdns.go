// Package localdns asks the DNS of the house for the names of its devices. Only private addresses are ever asked for.
package localdns

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

const atOnce = 8

// Lookup is net.Resolver.LookupAddr.
type Lookup func(ctx context.Context, addr string) ([]string, error)

// Names returns the name for every key whose address the DNS has an answer for; empty: it says there is none.
// Without an answer the key is missing and the error says why.
func Names(ctx context.Context, lookup Lookup, addrs map[string]string) (map[string]string, error) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		out   = map[string]string{}
		fails error
		free  = make(chan struct{}, atOnce)
	)
	for key, addr := range addrs {
		ip, err := netip.ParseAddr(addr)
		if err != nil || !ip.IsPrivate() {
			continue
		}
		free <- struct{}{}
		wg.Go(func() {
			defer func() { <-free }()
			one, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			names, err := lookup(one, ip.String())
			var dns *net.DNSError
			none := errors.As(err, &dns) && dns.IsNotFound
			mu.Lock()
			defer mu.Unlock()
			if err != nil && !none {
				fails = err
				return
			}
			out[key] = pick(names)
		})
	}
	wg.Wait()
	return out, fails
}

// pick takes the first in the alphabet, so that the page does not change its mind from round to round.
func pick(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return strings.TrimSuffix(slices.Min(names), ".")
}
