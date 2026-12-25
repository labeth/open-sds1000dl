// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/scpi/host"
	"github.com/labeth/open-dso-core/siggen"
	"github.com/labeth/open-dso-core/webserver/wire"
	scope "github.com/labeth/open-sds1000dl/app"
)

// pageRig is this scope's application as Run composes it (options), over a
// simulated board, its web server on a port of this computer.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-167
func pageRig(t *testing.T) (*scopeapp.Env, string) {
	t.Helper()
	return pageRigOn(t, nil)
}

// pageRigOn is pageRig over the board on makes of the simulated one.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-167
func pageRigOn(t *testing.T, on func(*simboard.Board) hal.Board) (*scopeapp.Env, string) {
	t.Helper()
	prof, err := scope.Profile(scope.Identity())
	if err != nil {
		t.Fatal(err)
	}
	prof.RawAccess.WholeMost = prof.RawAccess.MaxDepth // a stop reads the whole record as samples, as this scope's own board does
	bank := siggen.NewBank(2)
	if err := bank.Set(0, "sine,1e3,3,0"); err != nil {
		t.Fatal(err)
	}
	sim, err := simboard.New(simboard.Config{Profile: prof, Signals: bank, Depth: prof.MaxDepth})
	if err != nil {
		t.Fatal(err)
	}
	var b hal.Board = sim
	if on != nil {
		b = on(sim)
	}
	o := deviceComposition(t).options()
	handler, envs := make(chan http.Handler, 1), make(chan *scopeapp.Env, 1)
	o.Logf, o.Mark = t.Logf, func(string) {}
	o.MemoryLimit, o.SCPIHost, o.Listen = 0, host.Config{}, ""
	o.Display.Open = nil
	o.Serve = func(h http.Handler) { handler <- h }
	o.Started = func(e *scopeapp.Env) { envs <- e }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- scopeapp.Run(ctx, b, o) }()
	var env *scopeapp.Env
	select {
	case env = <-envs:
	case err := <-done:
		cancel()
		t.Fatal(err)
	}
	srv := httptest.NewServer(<-handler)
	t.Cleanup(func() {
		srv.Close()
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return env, srv.URL
}

// ask is one request to the page's server and its reply's bytes.
// TRLC-LINKS: REQ-SDS-164
func ask(t *testing.T, method, url, body string) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// pageC1 waits for a record after seq that ok takes and gives C1 of the
// page's reply: its V pp as measured and in its samples, the V/div it is
// drawn on, and the reply's number.
// TRLC-LINKS: REQ-SDS-164
func pageC1(t *testing.T, env *scopeapp.Env, url string, seq uint64, ok func(*sample.Frame) bool) (meas, codes, div float64, at uint64) {
	t.Helper()
	for end, good := time.Now().Add(20*time.Second), false; !good; time.Sleep(5 * time.Millisecond) {
		env.Frames.WithFrame(func(f *sample.Frame) { good = f != nil && f.Seq > seq && ok(f) })
		if time.Now().After(end) {
			t.Fatal("no record")
		}
	}
	f, err := wire.DecodeFrame(ask(t, http.MethodGet, url+"/api/frame.bin?since=0&cols=2048&full=1", ""))
	if err != nil || len(f.Traces) == 0 || f.Traces[0].Meas == nil {
		t.Fatalf("the page's reply: %v, %+v", err, f.Header)
	}
	tr := &f.Traces[0]
	lo, hi := math.Inf(1), math.Inf(-1)
	for i := range tr.Codes.Len() {
		v := tr.Volts(tr.Codes, i)
		lo, hi = min(lo, v), max(hi, v)
	}
	return tr.Meas.Vpp, hi - lo, math.Abs(tr.Scale.PerCodeV) * tr.Scale.CodesPerDiv, f.Header.Seq
}

// A stopped record keeps its volts on the page: a V/div set since draws it on
// the new divisions and moves neither its readings nor its samples' volts, and
// a tenfold probe factor makes them ten times. (Seen on the scope: 36.5 mVpp
// became 73.8 mVpp from 1 to 2 V/div.)
// TRLC-LINKS: REQ-SDS-163, REQ-SDS-164
func TestAStoppedRecordKeepsItsVoltsOnThePage(t *testing.T) {
	env, url := pageRig(t)
	stopped := func(f *sample.Frame) bool { return f.Lasting }
	pageC1(t, env, url, 0, func(*sample.Frame) bool { return true })
	env.Model.SetRunning(false)
	want, _, _, seq := pageC1(t, env, url, 0, stopped)
	if want < 2.9 || want > 3.2 {
		t.Fatalf("the stopped sine of 3 V pp measures %g V", want)
	}
	for _, tc := range []struct {
		row, text  string
		times, div float64
	}{{"ch1.vdiv", "2V", 1, 2}, {"ch1.probe", "10x", 10, 20}, {"ch1.vdiv", "50V", 10, 50}, {"ch1.probe", "1x", 1, 5}} {
		body, err := json.Marshal(map[string]string{"row": tc.row, "text": tc.text})
		if err != nil {
			t.Fatal(err)
		}
		if b := ask(t, http.MethodPost, url+"/api/sheets/set", string(body)); !strings.Contains(string(b), `"ok":true`) {
			t.Fatalf("%s %s: %s", tc.row, tc.text, b)
		}
		var meas, codes, div float64
		meas, codes, div, seq = pageC1(t, env, url, seq, stopped)
		if near := .03 * want * tc.times; math.Abs(meas-want*tc.times) > near || math.Abs(codes-want*tc.times) > near || math.Abs(div-tc.div) > .01*tc.div {
			t.Errorf("after %s %s: %.4g V pp measured, %.4g V in the samples, on %.4g V/div; want %.4g V on %g V/div", tc.row, tc.text, meas, codes, div, want*tc.times, tc.div)
		}
	}
}
