// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/webserver/wire"
	"github.com/labeth/open-sds1000-board/analog"
	"github.com/labeth/open-sds1000-board/usercal"
)

// describeUserCal names any stored probe responses on one line, in channel order.
// TRLC-LINKS: REQ-SDS-294
func TestDescribeUserCal(t *testing.T) {
	if got := describeUserCal(nil, "user-cal-dl.json"); !strings.HasPrefix(got, "none") {
		t.Errorf("nil: %q", got)
	}
	u0, err := (*analog.UserCal)(nil).WithGain(0, 1, 1.02)
	if err != nil {
		t.Fatal(err)
	}
	if got := describeUserCal(u0, "user-cal-dl.json"); got != "user-cal-dl.json: zeros at 0 V/div steps, gain factors at 1" {
		t.Errorf("without response: %q", got)
	}

	h := []float64{1, 1.02, 1.04, 1.01, 0.92, 0.80, 0.68, 0.55, 0.40, 0.38, 0.36, 0.34, 0.32, 0.30, 0.28, 0.26, 0.24, 0.22, 0.20, 0.18}
	u1, err := u0.WithResponse(analog.ChannelResponse{Ch: 1, Probe: 10, DfHz: 4e6, H: h, F3Hz: 72.8e6, SourceHz: 1e6})
	if err != nil {
		t.Fatal(err)
	}
	got1 := describeUserCal(u1, "user-cal-dl.json")
	if strings.Contains(got1, "\n") || !strings.Contains(got1, "response CH1 (10x, -3 dB 72.8 MHz)") {
		t.Errorf("one response: %q", got1)
	}

	u2, err := u1.WithResponse(analog.ChannelResponse{Ch: 2, Probe: 1, DfHz: 4e6, H: h, F3Hz: 0, SourceHz: 1e6})
	if err != nil {
		t.Fatal(err)
	}
	got2 := describeUserCal(u2, "user-cal-dl.json")
	if strings.Contains(got2, "\n") || !strings.Contains(got2, "responses CH1 (10x, -3 dB 72.8 MHz), CH2 (1x, 0..76 MHz)") {
		t.Errorf("two responses: %q", got2)
	}

	// Probe 0 (omitted in a hand-edited file) does not print "0x".
	uNoProbe, err := (*analog.UserCal)(nil).WithResponse(analog.ChannelResponse{Ch: 2, Probe: 0, DfHz: 4e6, H: h, F3Hz: 60e6, SourceHz: 1e6})
	if err != nil {
		t.Fatal(err)
	}
	gotNoProbe := describeUserCal(uNoProbe, "user-cal-dl.json")
	if strings.Contains(gotNoProbe, "0x") || !strings.Contains(gotNoProbe, "response CH2 (-3 dB 60.0 MHz)") {
		t.Errorf("probe omitted: %q", gotNoProbe)
	}
}

// respFakeScope is a minimal usercal.Scope feeding a synthetic 1 MHz 50 %
// square wave through a 2-pole low-pass for testing POST /api/usercal/response
// end-to-end through the running app's web routes.
type respFakeScope struct {
	rows map[string]string
	recs []usercal.RawRecord
	next int
}

func newRespFakeScope(fcHz float64, count int) *respFakeScope {
	const (
		sampleS = 4e-9 // 250 MS/s
		n       = 8192
		f0      = 1e6
		vpp     = 140.0
	)
	nyquist := 0.5 / sampleS
	type harm struct {
		w, amp float64
		m      int
	}
	var harms []harm
	for m := 1; ; m += 2 {
		f := float64(m) * f0
		if f >= nyquist*0.95 {
			break
		}
		u := f / fcHz
		h := 1 / (1 + u*u)
		sign := math.Sin(math.Pi * float64(m) * 0.5)
		harms = append(harms, harm{
			w:   2 * math.Pi * f * sampleS,
			amp: (2 * vpp / (math.Pi * float64(m))) * sign * h,
			m:   m,
		})
	}
	rng := rand.New(rand.NewPCG(11, 29))
	recs := make([]usercal.RawRecord, count)
	for r := range count {
		phi0 := rng.Float64() * 2 * math.Pi
		samples := make([]float64, n)
		for i := range samples {
			samples[i] = 128 + rng.NormFloat64()*0.4
		}
		for _, hm := range harms {
			sinD, cosD := math.Sincos(hm.w)
			sinP, cosP := math.Sincos(float64(hm.m) * phi0)
			for i := range n {
				samples[i] += hm.amp * cosP
				cosP, sinP = cosP*cosD-sinP*sinD, sinP*cosD+cosP*sinD
			}
		}
		recs[r] = usercal.RawRecord{Seq: uint64(r + 1), Samples: samples, SampleS: sampleS, FullRate: true}
	}
	return &respFakeScope{
		rows: map[string]string{
			"ch1.on": "On", "ch2.on": "On", "ch1.probe": "10x", "ch2.probe": "1x",
			"ch1.vdiv": "1V", "ch2.vdiv": "1V", "ch1.offset": "0V", "ch2.offset": "0V",
			"ch1.coupling": "DC", "ch2.coupling": "DC", "time.tdiv": "500us",
			"trig.type": "Edge", "trig.edge": "C1 Rise", "trig.mode": "Auto", "acq.mode": "Normal",
		},
		recs: recs,
	}
}

func (f *respFakeScope) Row(_ context.Context, id string) (string, error) { return f.rows[id], nil }
func (f *respFakeScope) SetRow(_ context.Context, id, text string) error {
	f.rows[id] = text
	return nil
}

func (f *respFakeScope) SetValue(_ context.Context, id string, _ float64) error {
	f.rows[id] = "set"
	return nil
}

func (f *respFakeScope) Record(context.Context) (codes [2][]uint8, vpc, off [2]float64, err error) {
	return codes, vpc, off, nil
}

func (f *respFakeScope) RawRecord(_ context.Context, _ int, afterSeq uint64) (usercal.RawRecord, error) {
	rec := f.recs[f.next%len(f.recs)]
	f.next++
	rec.Seq = afterSeq + 1
	return rec, nil
}

// GET /api/caps in the running application publishes the user calibration's
// probe responses at startup and refreshes them immediately after PUT, POST
// /api/usercal/response and DELETE without restarting.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-294
func TestCapsFollowUserCalRoutes(t *testing.T) {
	origRecs, origSettle := usercal.ResponseRecords, usercal.ResponseSettle
	t.Cleanup(func() { usercal.ResponseRecords, usercal.ResponseSettle = origRecs, origSettle })
	usercal.ResponseRecords, usercal.ResponseSettle = 8, 0

	dir := t.TempDir()
	// Pre-populate user-cal-dl.json with CH1 so startup loading is exercised too.
	h1 := []float64{1, 1.02, 1.04, 1.00, 0.90, 0.78, 0.64, 0.50, 0.40, 0.38, 0.36, 0.34, 0.32, 0.30, 0.28, 0.26, 0.24, 0.22, 0.20, 0.18}
	startCal, err := (*analog.UserCal)(nil).WithResponse(analog.ChannelResponse{
		Ch: 1, Probe: 10, DfHz: analog.ResponseDfHz, H: h1, F3Hz: 70e6, SourceHz: 1e6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := analog.SaveUserCal(filepath.Join(dir, analog.UserCalFile("dl")), startCal); err != nil {
		t.Fatal(err)
	}

	r := rigOn(t, &sram{signal: func(uint32, float64) float64 { return 0 }}, nullBus{}, nil, func(c *composition) {
		c.userCal = startUserCal(c.fe, dir)
		c.userCal.Scope = newRespFakeScope(75e6, 12)
	})

	fetchCaps := func() (wire.Caps, map[string]any) {
		t.Helper()
		body := r.get("/api/caps")
		var c wire.Caps
		if err := json.Unmarshal([]byte(body), &c); err != nil {
			t.Fatalf("caps json: %v", err)
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(body), &raw); err != nil {
			t.Fatalf("raw caps json: %v", err)
		}
		vert, _ := raw["vertical"].(map[string]any)
		return c, vert
	}
	fetchStatusGen := func() uint64 {
		t.Helper()
		var st struct {
			CapsGen uint64 `json:"caps_gen"`
		}
		if err := json.Unmarshal([]byte(r.get("/api/status")), &st); err != nil {
			t.Fatalf("status json: %v", err)
		}
		return st.CapsGen
	}

	// 1. Loaded at startup: CH1 is published immediately.
	cStart, _ := fetchCaps()
	if len(cStart.Vertical.Chain) != 1 || cStart.Vertical.Chain[0].Ch != 1 || cStart.Vertical.ChainF3Hz != 70e6 {
		t.Fatalf("startup caps: chain=%+v f3=%g", cStart.Vertical.Chain, cStart.Vertical.ChainF3Hz)
	}

	// 2. POST /api/usercal/response?ch=2 adds CH2 and updates caps without restart.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, r.url+"/api/usercal/response?ch=2&comment=bench", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.do(req)

	cResp, _ := fetchCaps()
	if cResp.Gen <= cStart.Gen {
		t.Fatalf("after response job: caps_gen %d did not advance past %d", cResp.Gen, cStart.Gen)
	}
	if gen := fetchStatusGen(); gen != cResp.Gen {
		t.Errorf("status caps_gen=%d, caps=%d", gen, cResp.Gen)
	}
	if len(cResp.Vertical.Chain) != 2 || cResp.Vertical.Chain[0].Ch != 1 || cResp.Vertical.Chain[1].Ch != 2 {
		t.Fatalf("after CH2 response job: chain=%+v", cResp.Vertical.Chain)
	}
	if cResp.Vertical.Chain[1].F3Hz <= 0 {
		t.Fatalf("measured CH2 f3_hz = %g, want > 0", cResp.Vertical.Chain[1].F3Hz)
	}
	wantMin := min(cResp.Vertical.Chain[0].F3Hz, cResp.Vertical.Chain[1].F3Hz)
	if cResp.Vertical.ChainF3Hz != wantMin {
		t.Errorf("after CH2 response job: chain_f3_hz = %g, want %g", cResp.Vertical.ChainF3Hz, wantMin)
	}

	// 3. PUT /api/usercal replaces the calibration (CH2 before CH1 in JSON still
	// publishes in canonical CH1, CH2 order).
	h2 := []float64{1, 0.99, 0.95, 0.88, 0.78, 0.66, 0.54, 0.42, 0.40, 0.38, 0.36, 0.34, 0.32, 0.30, 0.28, 0.26, 0.24, 0.22, 0.20, 0.18}
	putBody, err := json.Marshal(analog.UserCal{
		Response: []analog.ChannelResponse{
			{Ch: 2, Probe: 1, DfHz: analog.ResponseDfHz, H: h2, F3Hz: 51.5e6, SourceHz: 1e6},
			{Ch: 1, Probe: 10, DfHz: analog.ResponseDfHz, H: h1, F3Hz: 68.0e6, SourceHz: 1e6},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	putReq, err := http.NewRequestWithContext(t.Context(), http.MethodPut, r.url+"/api/usercal", bytes.NewReader(putBody))
	if err != nil {
		t.Fatal(err)
	}
	r.do(putReq)

	cPut, _ := fetchCaps()
	if cPut.Gen <= cResp.Gen {
		t.Fatalf("after PUT: caps_gen %d did not advance past %d", cPut.Gen, cResp.Gen)
	}
	if len(cPut.Vertical.Chain) != 2 || cPut.Vertical.Chain[0].Ch != 1 || cPut.Vertical.Chain[1].Ch != 2 {
		t.Fatalf("after PUT: chain=%+v", cPut.Vertical.Chain)
	}
	if cPut.Vertical.ChainF3Hz != 51.5e6 {
		t.Errorf("after PUT: chain_f3_hz = %g, want 51.5e6", cPut.Vertical.ChainF3Hz)
	}

	// 4. DELETE /api/usercal removes the calibration and omits chain and chain_f3_hz.
	delReq, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, r.url+"/api/usercal", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.do(delReq)

	cDel, vertDel := fetchCaps()
	if cDel.Gen <= cPut.Gen {
		t.Fatalf("after DELETE: caps_gen %d did not advance past %d", cDel.Gen, cPut.Gen)
	}
	if gen := fetchStatusGen(); gen != cDel.Gen {
		t.Errorf("after DELETE: status caps_gen=%d, caps=%d", gen, cDel.Gen)
	}
	if len(cDel.Vertical.Chain) != 0 || cDel.Vertical.ChainF3Hz != 0 {
		t.Errorf("after DELETE: chain=%+v f3=%g", cDel.Vertical.Chain, cDel.Vertical.ChainF3Hz)
	}
	if _, has := vertDel["chain"]; has {
		t.Errorf("after DELETE: vertical.chain must be omitted")
	}
	if _, has := vertDel["chain_f3_hz"]; has {
		t.Errorf("after DELETE: vertical.chain_f3_hz must be omitted")
	}
}
