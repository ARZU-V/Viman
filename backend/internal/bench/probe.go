// Package bench measures what a visitor sees while an app is redeployed:
// failed requests, the longest stretch with no successful answer, latency,
// and which version answered when. It knows nothing about Viman, so the same
// probe can be pointed at an app hosted anywhere (e.g. Coolify) for a fair
// comparison.
package bench

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Target is what to request. Host, when set, overrides the Host header, so
// a reverse proxy can be hit directly (http://127.0.0.1 + Host: app.example).
type Target struct {
	URL  string
	Host string
}

// Sample is one request.
type Sample struct {
	At      time.Time     `json:"at"`
	OK      bool          `json:"ok"` // HTTP status < 500 and no transport error
	Status  int           `json:"status"`
	Body    string        `json:"body"` // first 64 bytes, trimmed: the version marker
	Latency time.Duration `json:"latencyNs"`
	Err     string        `json:"err,omitempty"`
}

// Probe sends one request every interval (each in its own goroutine, so a
// slow answer does not delay the next one) until ctx ends.
func Probe(ctx context.Context, t Target, interval time.Duration) []Sample {
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 64},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var (
		mu      sync.Mutex
		samples []Sample
		wg      sync.WaitGroup
	)
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			sort.Slice(samples, func(i, j int) bool { return samples[i].At.Before(samples[j].At) })
			return samples
		case <-tick.C:
			wg.Add(1)
			go func() {
				defer wg.Done()
				s := once(client, t)
				mu.Lock()
				samples = append(samples, s)
				mu.Unlock()
			}()
		}
	}
}

func once(c *http.Client, t Target) Sample {
	s := Sample{At: time.Now()}
	req, err := http.NewRequest(http.MethodGet, t.URL, nil)
	if err != nil {
		s.Err = err.Error()
		return s
	}
	if t.Host != "" {
		req.Host = t.Host
	}
	resp, err := c.Do(req)
	s.Latency = time.Since(s.At)
	if err != nil {
		s.Err = err.Error()
		return s
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	s.Status = resp.StatusCode
	s.Body = strings.TrimSpace(string(b))
	s.OK = resp.StatusCode < 500
	return s
}

// Stats summarises a probe run.
type Stats struct {
	Requests int `json:"requests"`
	Failed   int `json:"failed"`
	// LongestOutage is the longest time between two successful answers
	// that had only failures in between (0 when nothing failed).
	LongestOutage time.Duration `json:"longestOutageNs"`
	P50           time.Duration `json:"p50Ns"`
	P95           time.Duration `json:"p95Ns"`
	P99           time.Duration `json:"p99Ns"`
	Max           time.Duration `json:"maxNs"`
	// Versions is the sequence of distinct bodies that answered, in order,
	// e.g. ["v1", "v2"]. A clean swap has each version once.
	Versions []string `json:"versions"`
	// FirstSeen is when each version first answered.
	FirstSeen map[string]time.Time `json:"firstSeen"`
	Errors    map[string]int       `json:"errors,omitempty"` // failure reason → count
}

// Summarize computes Stats from samples sorted by time.
func Summarize(samples []Sample) Stats {
	st := Stats{Requests: len(samples), FirstSeen: map[string]time.Time{}, Errors: map[string]int{}}
	var lat []time.Duration
	var lastOK time.Time
	failedSince := false
	for _, s := range samples {
		if !s.OK {
			st.Failed++
			reason := s.Err
			if reason == "" {
				reason = fmt.Sprintf("HTTP %d", s.Status)
			}
			st.Errors[shorten(reason)]++
			failedSince = true
			continue
		}
		lat = append(lat, s.Latency)
		if failedSince && !lastOK.IsZero() {
			if gap := s.At.Sub(lastOK); gap > st.LongestOutage {
				st.LongestOutage = gap
			}
		}
		failedSince = false
		lastOK = s.At
		if _, seen := st.FirstSeen[s.Body]; !seen {
			st.FirstSeen[s.Body] = s.At
		}
		if n := len(st.Versions); n == 0 || st.Versions[n-1] != s.Body {
			st.Versions = append(st.Versions, s.Body)
		}
	}
	if len(st.Errors) == 0 {
		st.Errors = nil
	}
	if len(lat) > 0 {
		sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
		pick := func(p float64) time.Duration { return lat[int(p*float64(len(lat)-1))] }
		st.P50, st.P95, st.P99, st.Max = pick(0.50), pick(0.95), pick(0.99), lat[len(lat)-1]
	}
	return st
}

// CleanSwap reports whether versions changed at most once per expected
// switch and never went back (no flapping between old and new).
func (st Stats) CleanSwap() bool {
	seen := map[string]bool{}
	for _, v := range st.Versions {
		if seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

func shorten(s string) string {
	// Strip the URL out of Go's transport errors, which repeat per request.
	if i := strings.LastIndex(s, ": "); i >= 0 && strings.HasPrefix(s, "Get ") {
		s = s[i+2:]
	}
	if len(s) > 80 {
		s = s[:80] + "…"
	}
	return s
}
