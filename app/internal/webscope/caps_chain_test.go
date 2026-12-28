// ENGMODEL-OWNER-UNIT: FU-APP-WEB

package webscope

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/wire"
	"github.com/labeth/open-sds1000-board/analog"
	"github.com/labeth/open-sds1000dl/app/internal/board"
)

// sampleResponse builds a valid measured channel response for tests.
func sampleResponse(ch int, probe, f3Hz float64, h []float64) analog.ChannelResponse {
	return analog.ChannelResponse{
		Ch:       ch,
		Probe:    probe,
		DfHz:     analog.ResponseDfHz,
		H:        h,
		F3Hz:     f3Hz,
		SourceHz: 1e6,
	}
}

// capsServer builds a capabilities-serving HTTP handler over a real
// analog.FrontEnd so user calibration changes are reflected live.
func capsServer(t *testing.T) (*analog.FrontEnd, http.Handler) {
	t.Helper()
	g := newGoldenEngine(goldenNative(31))
	fe := analog.New(remoteSPI{}, func(time.Duration) {}, nil)
	lv := board.New(g, fe)
	sc := New(g, fe, lv, nil, nil, WithBoard(cmlBoard(t, fe))).WithCaps()
	return fe, webserver.New(sc).Handler()
}

// getCaps fetches /api/caps and returns both the decoded struct and raw JSON
// vertical map so omitted fields can be verified.
func getCaps(t *testing.T, h http.Handler) (wire.Caps, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/caps", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/caps: status %d: %s", rec.Code, rec.Body.String())
	}
	var c wire.Caps
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		t.Fatalf("unmarshal caps: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("unmarshal raw caps: %v", err)
	}
	vert, _ := raw["vertical"].(map[string]any)
	return c, vert
}

// getCapsGenFromStatus reads caps_gen from GET /api/status.
func getCapsGenFromStatus(t *testing.T, h http.Handler) uint64 {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status: status %d: %s", rec.Code, rec.Body.String())
	}
	var st struct {
		CapsGen uint64 `json:"caps_gen"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	return st.CapsGen
}

// Capabilities omit vertical.chain and vertical.chain_f3_hz when no response is
// stored, publish one or two channels in channel order with ChainF3Hz equal to
// the lowest positive F3Hz across published channels (or omitted when none is
// positive), and follow user calibration changes at run time without a restart.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-294
func TestCapsChainFromUserCal(t *testing.T) {
	fe, h := capsServer(t)

	// 1. No user calibration: no chain, chain_f3_hz omitted.
	c0, vert0 := getCaps(t, h)
	if len(c0.Vertical.Chain) != 0 || c0.Vertical.ChainF3Hz != 0 {
		t.Fatalf("without user cal: chain=%+v f3=%g, want empty/0", c0.Vertical.Chain, c0.Vertical.ChainF3Hz)
	}
	if _, has := vert0["chain"]; has {
		t.Errorf("without user cal: vertical.chain must be omitted, got %v", vert0["chain"])
	}
	if _, has := vert0["chain_f3_hz"]; has {
		t.Errorf("without user cal: vertical.chain_f3_hz must be omitted, got %v", vert0["chain_f3_hz"])
	}
	if gen := getCapsGenFromStatus(t, h); gen != c0.Gen {
		t.Errorf("status caps_gen=%d, caps=%d", gen, c0.Gen)
	}

	// User calibration with gain only (no responses) still omits chain and chain_f3_hz.
	gainOnly, err := (*analog.UserCal)(nil).WithGain(0, 1, 1.02)
	if err != nil {
		t.Fatal(err)
	}
	fe.SetUserCal(gainOnly, nil, "user-cal-dl.json")
	cGain, vertGain := getCaps(t, h)
	if _, has := vertGain["chain"]; has {
		t.Errorf("gain-only user cal: vertical.chain must be omitted, got %v", vertGain["chain"])
	}
	if _, has := vertGain["chain_f3_hz"]; has {
		t.Errorf("gain-only user cal: vertical.chain_f3_hz must be omitted, got %v", vertGain["chain_f3_hz"])
	}
	if cGain.Gen != c0.Gen {
		t.Errorf("gain-only user cal moved caps_gen from %d to %d", c0.Gen, cGain.Gen)
	}

	// 2. One channel response (CH1).
	h1 := []float64{1, 1.02, 1.05, 1.08, 0.95, 0.80, 0.65, 0.50, 0.40, 0.38, 0.36, 0.34, 0.32, 0.30, 0.28, 0.26, 0.24, 0.22, 0.20, 0.18}
	r1 := sampleResponse(1, 10, 72.8e6, h1)
	u1, err := gainOnly.WithResponse(r1)
	if err != nil {
		t.Fatal(err)
	}
	fe.SetUserCal(u1, nil, "user-cal-dl.json")

	c1, vert1 := getCaps(t, h)
	if c1.Gen <= c0.Gen {
		t.Fatalf("adding CH1 response did not advance caps_gen: was %d, now %d", c0.Gen, c1.Gen)
	}
	if gen := getCapsGenFromStatus(t, h); gen != c1.Gen {
		t.Errorf("status caps_gen=%d, caps=%d", gen, c1.Gen)
	}
	if len(c1.Vertical.Chain) != 1 {
		t.Fatalf("with CH1: got %d chain entries, want 1", len(c1.Vertical.Chain))
	}
	got1 := c1.Vertical.Chain[0]
	if got1.Ch != 1 || got1.Probe != 10 || got1.DfHz != analog.ResponseDfHz || got1.F3Hz != 72.8e6 || !slices.Equal(got1.H, h1) {
		t.Errorf("CH1 entry = %+v, want ch=1 probe=10 df=%g f3=72.8e6 h=%v", got1, analog.ResponseDfHz, h1)
	}
	if c1.Vertical.ChainF3Hz != 72.8e6 {
		t.Errorf("with CH1: chain_f3_hz = %g, want 72.8e6", c1.Vertical.ChainF3Hz)
	}
	if _, has := vert1["chain_f3_hz"]; !has {
		t.Errorf("with CH1: vertical.chain_f3_hz missing from JSON")
	}

	// 3. Two channel responses: CH2 has a lower F3Hz than CH1 -> ChainF3Hz = CH2's.
	h2 := []float64{1, 0.99, 0.96, 0.90, 0.81, 0.70, 0.58, 0.45, 0.40, 0.38, 0.36, 0.34, 0.32, 0.30, 0.28, 0.26, 0.24, 0.22, 0.20, 0.18}
	r2 := sampleResponse(2, 1, 55.2e6, h2)
	u2, err := u1.WithResponse(r2)
	if err != nil {
		t.Fatal(err)
	}
	fe.SetUserCal(u2, nil, "user-cal-dl.json")

	c2, _ := getCaps(t, h)
	if c2.Gen <= c1.Gen {
		t.Fatalf("adding CH2 response did not advance caps_gen: was %d, now %d", c1.Gen, c2.Gen)
	}
	if len(c2.Vertical.Chain) != 2 || c2.Vertical.Chain[0].Ch != 1 || c2.Vertical.Chain[1].Ch != 2 {
		t.Fatalf("with two channels: chain = %+v", c2.Vertical.Chain)
	}
	if c2.Vertical.Chain[1].Probe != 1 || !slices.Equal(c2.Vertical.Chain[1].H, h2) || c2.Vertical.Chain[1].F3Hz != 55.2e6 {
		t.Errorf("CH2 entry = %+v", c2.Vertical.Chain[1])
	}
	if c2.Vertical.ChainF3Hz != 55.2e6 {
		t.Errorf("with two channels: chain_f3_hz = %g, want 55.2e6 (lowest positive)", c2.Vertical.ChainF3Hz)
	}

	// 4. F3Hz == 0 handling: one channel 0 and the other positive -> picks the positive one;
	// both 0 -> ChainF3Hz is 0 and omitted in JSON.
	uOneZero, err := (*analog.UserCal)(nil).WithResponse(sampleResponse(1, 10, 0, h1))
	if err != nil {
		t.Fatal(err)
	}
	uOneZero, err = uOneZero.WithResponse(sampleResponse(2, 10, 64e6, h2))
	if err != nil {
		t.Fatal(err)
	}
	fe.SetUserCal(uOneZero, nil, "user-cal-dl.json")
	cOneZero, _ := getCaps(t, h)
	if cOneZero.Vertical.ChainF3Hz != 64e6 {
		t.Errorf("one zero + one positive F3: chain_f3_hz = %g, want 64e6", cOneZero.Vertical.ChainF3Hz)
	}

	uBothZero, err := (*analog.UserCal)(nil).WithResponse(sampleResponse(1, 10, 0, h1))
	if err != nil {
		t.Fatal(err)
	}
	uBothZero, err = uBothZero.WithResponse(sampleResponse(2, 10, 0, h2))
	if err != nil {
		t.Fatal(err)
	}
	fe.SetUserCal(uBothZero, nil, "user-cal-dl.json")
	cBothZero, vertBothZero := getCaps(t, h)
	if len(cBothZero.Vertical.Chain) != 2 {
		t.Fatalf("both zero F3: got %d chain entries, want 2", len(cBothZero.Vertical.Chain))
	}
	if cBothZero.Vertical.ChainF3Hz != 0 {
		t.Errorf("both zero F3: chain_f3_hz = %g, want 0", cBothZero.Vertical.ChainF3Hz)
	}
	if _, has := vertBothZero["chain_f3_hz"]; has {
		t.Errorf("both zero F3: vertical.chain_f3_hz must be omitted, got %v", vertBothZero["chain_f3_hz"])
	}

	// 5. Removing user calibration at run time clears chain and bumps caps_gen.
	fe.SetUserCal(nil, nil, "")
	cDel, vertDel := getCaps(t, h)
	if cDel.Gen <= cBothZero.Gen {
		t.Fatalf("clearing user cal did not advance caps_gen: was %d, now %d", cBothZero.Gen, cDel.Gen)
	}
	if len(cDel.Vertical.Chain) != 0 || cDel.Vertical.ChainF3Hz != 0 {
		t.Errorf("after delete: chain=%+v f3=%g", cDel.Vertical.Chain, cDel.Vertical.ChainF3Hz)
	}
	if _, has := vertDel["chain"]; has {
		t.Errorf("after delete: vertical.chain must be omitted")
	}
	if _, has := vertDel["chain_f3_hz"]; has {
		t.Errorf("after delete: vertical.chain_f3_hz must be omitted")
	}
}

// Concurrent GET /api/caps and GET /api/status requests while SetUserCal swaps
// calibration tables run without data races and always return valid JSON.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-294
func TestCapsChainConcurrentUpdates(t *testing.T) {
	fe, h := capsServer(t)
	h1 := []float64{1, 1.01, 1.03, 0.98, 0.88, 0.75, 0.60, 0.48, 0.40, 0.38, 0.36, 0.34, 0.32, 0.30, 0.28, 0.26, 0.24, 0.22, 0.20, 0.18}
	h2 := []float64{1, 0.99, 0.94, 0.85, 0.74, 0.62, 0.50, 0.40, 0.40, 0.38, 0.36, 0.34, 0.32, 0.30, 0.28, 0.26, 0.24, 0.22, 0.20, 0.18}
	u1, err := (*analog.UserCal)(nil).WithResponse(sampleResponse(1, 10, 70e6, h1))
	if err != nil {
		t.Fatal(err)
	}
	u2, err := u1.WithResponse(sampleResponse(2, 1, 52e6, h2))
	if err != nil {
		t.Fatal(err)
	}
	states := []*analog.UserCal{nil, u1, u2}

	stop := make(chan struct{})
	var writerWG, readerWG sync.WaitGroup
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			fe.SetUserCal(states[i%len(states)], nil, "user-cal-dl.json")
		}
	}()
	for range 4 {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			for range 40 {
				c, _ := getCaps(t, h)
				if len(c.Vertical.Chain) > 2 {
					t.Errorf("unexpected chain len %d", len(c.Vertical.Chain))
				}
				_ = getCapsGenFromStatus(t, h)
			}
		}()
	}
	readerWG.Wait()
	close(stop)
	writerWG.Wait()
}
