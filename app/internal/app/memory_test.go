// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/scpi/host"
	"github.com/labeth/open-dso-core/siggen"
	scope "github.com/labeth/open-sds1000dl/app"
)

// measuredExactly runs test t in a process of its own whose collector stops the
// program while it marks, and reports whether this is that process. Marking
// beside the program counts all that is allocated meanwhile as reachable: on a
// loaded computer garbage by the megabyte.
func measuredExactly(t *testing.T) bool {
	t.Helper()
	const exact = "gcstoptheworld=1"
	if strings.Contains(os.Getenv("GODEBUG"), exact) {
		return true
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=0")
	cmd.Env = append(os.Environ(), "GODEBUG="+exact)
	out, err := cmd.CombinedOutput()
	for line := range strings.Lines(string(out)) {
		if strings.Contains(line, "_test.go:") {
			t.Log(strings.TrimSpace(line))
		}
	}
	if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" ") {
		t.Errorf("measured in a process of its own: %v", err)
	}
	return false
}

// peakLive is the most memory reachable while fn runs, in bytes, by collection
// after collection.
func peakLive(fn func()) uint64 {
	stop, peak := make(chan struct{}), make(chan uint64)
	go func() {
		s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
		var most uint64
		for {
			runtime.GC()
			metrics.Read(s)
			most = max(most, s[0].Value.Uint64())
			select {
			case <-stop:
				peak <- most
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	fn()
	close(stop)
	return <-peak
}

// Nothing the user does keeps more in memory than the table allows for, and
// the table is the profile's.
// TRLC-LINKS: REQ-SDS-164
func TestTheScopeLivesInItsMemory(t *testing.T) {
	if !measuredExactly(t) {
		return
	}
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	prof, err := scope.Profile(scope.Identity())
	if err != nil {
		t.Fatal(err)
	}
	if prof.MaxDepth != deepestRecord || prof.Budget.RecordSlots != 0 {
		t.Errorf("the profile's record is %d samples in %d memories, the table's %d in none", prof.MaxDepth, prof.Budget.RecordSlots, deepestRecord)
	}
	if n := prof.Budget.DepthCaps["superres_bins"]; n == 0 || n*40 > 12<<20 {
		t.Errorf("a super-resolution of %d bins of 40 bytes does not fit its line", n)
	}
	if w := worstMemory(); w+w*gcPercent/100 > appMemoryLimit {
		t.Errorf("%d bytes at the worst and %d%% of garbage are over %d", w, gcPercent, appMemoryLimit)
	}
	sim, err := simboard.New(simboard.Config{Profile: prof, Signals: siggen.NewBank(2)})
	if err != nil {
		t.Fatal(err)
	}
	o := deviceComposition(t).options()
	if o.GCPercent != gcPercent || o.MemoryLimit != appMemoryLimit {
		t.Errorf("the app runs with %d%% garbage and a limit of %d", o.GCPercent, o.MemoryLimit)
	}
	o.Logf, o.Mark = func(string, ...any) {}, func(string) {}
	o.MemoryLimit, o.SCPIHost, o.Listen = 0, host.Config{}, ""
	o.Display.Open = nil
	handler := make(chan http.Handler, 1)
	o.Serve = func(h http.Handler) { handler <- h }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- scopeapp.Run(ctx, sim, o) }()
	srv := httptest.NewServer(<-handler)
	defer func() {
		srv.Close()
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	ask := func(path, body string) {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close() //nolint:errcheck // read to its end
		if body == "" {
			_, err = io.Copy(io.Discard, res.Body)
		} else if b, e := io.ReadAll(res.Body); e != nil || !strings.Contains(string(b), `"ok":true`) {
			t.Fatalf("%s %s: %s %v", path, body, b, e)
		}
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", path, res.StatusCode, err)
		}
	}
	for _, s := range []struct {
		name string
		do   func()
	}{
		{"run", func() { time.Sleep(2 * time.Second) }},
		{"page", func() { ask("/api/frame.bin?full=1&cols=2048", "") }},
		{"picture", func() { ask("/api/screen.png", "") }},
		{"auto in bus", func() {
			ask("/api/panel", `{"workspace":"bus"}`)
			ask("/api/panel", `{"button":"auto","for":"bus"}`)
			time.Sleep(5 * time.Second)
		}},
		{"stop", func() { ask("/api/panel", `{"button":"run"}`); time.Sleep(time.Second) }},
		{"page of the stopped record", func() { ask("/api/frame.bin?full=1&cols=2048", "") }},
	} {
		live, most := peakLive(s.do), worstMemory()
		t.Logf("%s: %.1f MB live", s.name, float64(live)/(1<<20))
		if live > uint64(most) {
			t.Errorf("%s: %d bytes live, the table has %d", s.name, live, most)
		}
	}
}
