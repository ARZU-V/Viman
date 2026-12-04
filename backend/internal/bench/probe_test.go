package bench

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func at(ms int) time.Time { return time.Unix(0, 0).Add(time.Duration(ms) * time.Millisecond) }

func TestSummarizeCountsOutageAndVersions(t *testing.T) {
	s := []Sample{
		{At: at(0), OK: true, Body: "v1", Latency: 2 * time.Millisecond},
		{At: at(50), OK: true, Body: "v1", Latency: 4 * time.Millisecond},
		{At: at(100), Err: "connection refused"},
		{At: at(150), Status: 502},
		{At: at(200), OK: true, Body: "v2", Latency: 6 * time.Millisecond},
		{At: at(250), OK: true, Body: "v2", Latency: 8 * time.Millisecond},
	}
	st := Summarize(s)
	if st.Requests != 6 || st.Failed != 2 {
		t.Fatalf("requests=%d failed=%d", st.Requests, st.Failed)
	}
	if st.LongestOutage != 150*time.Millisecond {
		t.Errorf("outage = %v, want 150ms (last OK at 50 → next OK at 200)", st.LongestOutage)
	}
	if len(st.Versions) != 2 || st.Versions[0] != "v1" || st.Versions[1] != "v2" || !st.CleanSwap() {
		t.Errorf("versions = %v", st.Versions)
	}
	if st.Errors["connection refused"] != 1 || st.Errors["HTTP 502"] != 1 {
		t.Errorf("errors = %v", st.Errors)
	}
	if st.P50 != 4*time.Millisecond || st.Max != 8*time.Millisecond {
		t.Errorf("p50=%v max=%v", st.P50, st.Max)
	}
}

func TestFlappingIsNotACleanSwap(t *testing.T) {
	st := Summarize([]Sample{
		{At: at(0), OK: true, Body: "v1"},
		{At: at(1), OK: true, Body: "v2"},
		{At: at(2), OK: true, Body: "v1"},
	})
	if st.CleanSwap() || st.LongestOutage != 0 {
		t.Fatalf("versions %v outage %v", st.Versions, st.LongestOutage)
	}
}

// The probe itself, against a server that switches version and fails for
// a moment in between.
func TestProbeSeesSwitchAndFailures(t *testing.T) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "app.test" {
			http.Error(w, "wrong host "+r.Host, http.StatusBadGateway)
			return
		}
		switch i := n.Add(1); {
		case i < 5:
			w.Write([]byte("v1"))
		case i < 7:
			http.Error(w, "down", http.StatusServiceUnavailable)
		default:
			w.Write([]byte("v2"))
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	st := Summarize(Probe(ctx, Target{URL: srv.URL, Host: "app.test"}, 10*time.Millisecond))
	if st.Requests < 10 || st.Failed != 2 || st.LongestOutage <= 0 {
		t.Fatalf("stats = %+v", st)
	}
	if len(st.Versions) != 2 || st.Versions[0] != "v1" || st.Versions[1] != "v2" {
		t.Fatalf("versions = %v", st.Versions)
	}
}
