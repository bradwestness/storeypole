package storeypole

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type httpFixture struct {
	code    int
	body    string
	timeout bool
}

type httpKey struct {
	method string
	url    string
}

type virtualHost struct {
	seed        uint64
	clock       time.Time
	random      *rand.Rand
	db          map[string]string
	fs          map[string]string
	responses   map[httpKey]httpFixture
	requests    map[httpKey][]string
	netFixtures map[netKey]netFixture
	netCalls    map[netKey][]string
	stdin       string
	stdout      strings.Builder
	stderr      strings.Builder
}

func newVirtualHost(seed uint64) *virtualHost {
	host := &virtualHost{
		clock: time.Unix(0, 0).UTC(),
		db:    make(map[string]string), fs: make(map[string]string),
		responses: make(map[httpKey]httpFixture), requests: make(map[httpKey][]string),
		netFixtures: make(map[netKey]netFixture), netCalls: make(map[netKey][]string),
	}
	host.reseed(seed)
	return host
}

func (h *virtualHost) reseed(seed uint64) {
	h.seed = seed
	h.random = rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}

func scenarioText(text string) string {
	value, _ := syntax.DecodeString(strings.TrimPrefix(strings.TrimSpace(text), "b"))
	return value
}

func (h *virtualHost) store(name string) map[string]string {
	if name == "db" {
		return h.db
	}
	return h.fs
}

func (h *virtualHost) setup(expr string) error {
	if fields := syntax.MatchStore(expr); fields != nil {
		store, key := h.store(fields[1]), scenarioText(fields[2])
		if fields[3] == "is absent" {
			delete(store, key)
		} else {
			store[key] = scenarioText(strings.TrimPrefix(fields[3], "="))
		}
		return nil
	}
	if fields := syntax.MatchHTTP(expr); fields != nil {
		key := httpKey{method: fields[1], url: scenarioText(fields[2])}
		if fields[3] == "-> timeout" {
			h.responses[key] = httpFixture{timeout: true}
		} else if response := syntax.MatchHTTPResponse(fields[3]); response != nil {
			code, _ := strconv.Atoi(response[1])
			h.responses[key] = httpFixture{code: code, body: scenarioText(response[2])}
		}
		return nil
	}
	if fields := syntax.MatchNet(expr); fields != nil {
		key := netKey{network: fields[1], address: scenarioText(fields[2])}
		if fields[3] == "-> timeout" {
			h.netFixtures[key] = netFixture{timeout: true}
		} else if response := syntax.MatchNetResponse(fields[3]); response != nil {
			h.netFixtures[key] = netFixture{body: scenarioText(response[1])}
		}
		return nil
	}
	name, value, ok := strings.Cut(expr, "=")
	if !ok {
		return fmt.Errorf("unrecognized scenario setup %q", expr)
	}
	value = strings.TrimSpace(value)
	switch strings.TrimSpace(name) {
	case "stdin":
		h.stdin = scenarioText(value)
		return nil
	case "clock":
		clock, err := time.Parse(time.RFC3339Nano, scenarioText(value))
		h.clock = clock
		return err
	case "seed":
		n, err := syntax.ParseSigned(value, 64)
		if err != nil {
			return err
		}
		h.reseed(uint64(n))
		return nil
	}
	return fmt.Errorf("unrecognized scenario setup %q", expr)
}

func (h *virtualHost) advance(expr string) error {
	text, ok := strings.CutPrefix(expr, "advance_clock(")
	if !ok {
		return fmt.Errorf("expected advance_clock call")
	}
	duration, err := time.ParseDuration(strings.TrimSpace(strings.TrimSuffix(text, ")")))
	if err == nil {
		h.clock = h.clock.Add(duration)
	}
	return err
}

func (h *virtualHost) httpCounts() map[httpKey]int {
	counts := make(map[httpKey]int, len(h.requests))
	for k, list := range h.requests {
		counts[k] = len(list)
	}
	return counts
}

func (h *virtualHost) httpDelta(before map[httpKey]int) map[httpKey]int {
	delta := make(map[httpKey]int, len(h.requests))
	for k, list := range h.requests {
		if n := len(list) - before[k]; n > 0 {
			delta[k] = n
		}
	}
	return delta
}

func (h *virtualHost) checkState(expr string) (bool, any, bool) {
	if fields := syntax.MatchStore(expr); fields != nil {
		value, present := h.store(fields[1])[scenarioText(fields[2])]
		if fields[3] == "is absent" {
			return !present, value, true
		}
		return present && value == scenarioText(strings.TrimPrefix(fields[3], "==")), value, true
	}
	if fields := syntax.MatchHTTP(expr); fields != nil {
		return checkCallLog(h.requests[httpKey{method: fields[1], url: scenarioText(fields[2])}], fields[3])
	}
	if fields := syntax.MatchNet(expr); fields != nil {
		return checkCallLog(h.netCalls[netKey{network: fields[1], address: scenarioText(fields[2])}], fields[3])
	}
	return false, nil, false
}

func checkCallLog(calls []string, directive string) (bool, any, bool) {
	switch directive {
	case "was called":
		return len(calls) != 0, len(calls), true
	case "was not called":
		return len(calls) == 0, len(calls), true
	default:
		if count, lastCall, ok := syntax.MatchHTTPCalledCount(directive); ok && !lastCall {
			return len(calls) == count, len(calls), true
		}
		body := scenarioText(strings.TrimPrefix(directive, "was called with "))
		for _, call := range calls {
			if body == call {
				return true, calls, true
			}
		}
		return false, calls, true
	}
}
