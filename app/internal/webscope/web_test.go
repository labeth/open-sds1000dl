// ENGMODEL-OWNER-UNIT: FU-APP-WEB

package webscope

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-sds1000-board/analog"
	"github.com/labeth/open-sds1000dl/app/internal/board"
	engine "github.com/labeth/open-sds1000dl/app/internal/scopeapi"
)

// fakeScope records setter calls and serves a canned frame. Status-visible
// writes are ALSO mirrored into stats so /api/status round-trips them like
// the real engine: the browser suites poll status every second, and a double
// that keeps serving boot state reverts the UI's optimistically-applied
// controls whenever the focus guard doesn't cover them — a whole class of
// e2e flakes (trig type/source, RUN/STOP label, level readout). Every method
// holds mu: the browser suites' handlers run on concurrent goroutines.
type fakeScope struct {
	mu       sync.Mutex
	stats    engine.Stats
	frame    *sample.Frame
	frameGen func() *sample.Frame // when set, WithFrame serves this instead
	fresh    bool

	running  *bool
	norm     *bool
	tdiv     *float64
	trigCode *uint16
	slope    *bool
	source   *int
	offCh    int
	offCode  *uint16
	single   bool
	trigPos  float64
	memDepth int
	holdoff  float64
	calls    [][2]any

	zones        []engine.Zone
	zoneMode     int
	mask         *engine.Mask
	lastMask     *engine.Mask // the last one installed (mask may be cleared since)
	maskMode     int
	maskCleared  bool
	maskRing     []engine.MaskFail
	serialParams engine.SerialParams
	serialMode   int
	bodeOn       bool
	bodeRef      int
	bodeDut      int
	bodeCleared  bool
	bodePts      []engine.BodePoint

	acqLog   []engine.AcqSample
	halfRate float64
	cmdLog   []engine.CmdNote
}

func (f *fakeScope) SetOffsetDAC(ch int, code uint16) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.offCh, f.offCode = ch, &code
}

// SetSingle arms NORM like the engine (Engine.SetSingle calls SetNorm(true)),
// which the page also shows at once.
func (f *fakeScope) SetSingle() {
	f.mu.Lock()
	defer f.mu.Unlock()
	on := true
	f.single, f.stats.Single, f.norm, f.stats.Norm = true, true, &on, true
}

func (f *fakeScope) QuietRLock() {}

func (f *fakeScope) QuietRUnlock() {}

func (f *fakeScope) Tune(t engine.TuneVals) engine.TuneVals { return t }

func (f *fakeScope) TuneSnapshot() engine.TuneVals { return engine.TuneVals{} }

func (f *fakeScope) SetTrigPosFrac(frac float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trigPos = frac
	f.stats.TrigPosFrac = frac
}

func (f *fakeScope) SetMemDepth(n int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memDepth = n
	f.stats.MemDepth = n
	return n
}

func (f *fakeScope) SetFramePeriod(ms int) int { return ms }

func (f *fakeScope) SetStreamMode(on bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stats.Stream = on
	return on
}

func (f *fakeScope) SetHoldoff(sec float64) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdoff = sec
	f.stats.HoldoffS = sec
	return sec
}

func (f *fakeScope) SetZones(z []engine.Zone) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.zones, f.stats.ZoneCount = z, len(z)
}

// TRLC-LINKS: REQ-SDS-162
func (f *fakeScope) Zones() []engine.Zone {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.zones
}

func (f *fakeScope) SetZoneMode(m int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.zoneMode = m
	f.stats.ZoneMode = m
}

func (f *fakeScope) SetMask(m *engine.Mask) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mask = m
	if m != nil {
		f.lastMask = m
	}
	f.stats.MaskSet = m != nil
	f.stats.MaskGen++
}

func (f *fakeScope) SetMaskMode(m int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.maskMode = m
	f.stats.MaskMode = m
}

func (f *fakeScope) ClearMaskFails() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.maskCleared = true
}

func (f *fakeScope) MaskFails() []engine.MaskFail {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maskRing
}

func (f *fakeScope) SetSerialParams(p engine.SerialParams) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.serialParams = p
}

func (f *fakeScope) SerialConfig() engine.SerialParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.serialParams
}

func (f *fakeScope) SetSerialMode(m int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.serialMode = m
	f.stats.SerialMode = m
}

func (f *fakeScope) SetBodeMode(on bool, ref, dut int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodeOn, f.bodeRef, f.bodeDut = on, ref, dut
	f.stats.BodeMode, f.stats.BodeRef, f.stats.BodeDut = 0, ref, dut // the engine reports them
	if on {
		f.stats.BodeMode = 1
	}
}

func (f *fakeScope) ClearBode() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodeCleared = true
}

func (f *fakeScope) BodePoints() []engine.BodePoint {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodePts
}

func (f *fakeScope) AcqLog(_ int) ([]engine.AcqSample, float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.acqLog, f.halfRate
}

func (f *fakeScope) CmdLog(_ int) []engine.CmdNote {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cmdLog
}

func (f *fakeScope) NoteCmd(name string, val float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cmdLog = append(f.cmdLog, engine.CmdNote{Name: name, Val: val})
}

func (f *fakeScope) SetTrigType(t int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]any{"trigtype", t})
	f.stats.TrigType = t
}

func (f *fakeScope) SetAcqMode(m int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]any{"acqmode", m})
	f.stats.AcqMode = m
}

func (f *fakeScope) SetAvgCount(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]any{"avgcount", n})
	f.stats.AvgCount = n
}

func (f *fakeScope) SetEresLen(l int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]any{"eres", l})
	f.stats.EresLen = l
}

func (f *fakeScope) SetPulseParams(lvl, wMin, wMax float64, cond int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]any{"pulse", []any{lvl, wMin, wMax, cond}})
}

func (f *fakeScope) SetSlopeParams(lo, hi, tMin, tMax float64, cond int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]any{"slope", []any{lo, hi, tMin, tMax, cond}})
}

func (f *fakeScope) SetVideoParams(std, line int, neg bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]any{"video", []any{std, line, neg}})
}

func (f *fakeScope) lastCall() [2]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return [2]any{}
	}
	return f.calls[len(f.calls)-1]
}

// fakeAnalog records SetVdiv calls.
type fakeAnalog struct {
	ch, idx  int
	set      bool
	offCh    int
	offVolts float64
	probe    [2]float64
	cpl      [2]int
}

func (f *fakeAnalog) SetVdiv(ch, idx int) error {
	f.ch, f.idx, f.set = ch, idx, true
	return nil
}

func (f *fakeAnalog) Snapshot() ([2]int, bool) { return [2]int{f.idx, f.idx}, f.set }

func (f *fakeAnalog) SetOffset(ch int, volts float64) uint16 {
	c := uint16(10223 - int(volts*100))
	f.offCh, f.offVolts = ch, volts
	return c
}

func (f *fakeAnalog) OffsetVolts(_ int, code uint16) float64 {
	return float64(10223-int(code)) / 100
}

func (f *fakeAnalog) CalSource() string { return "defaults" }

func (f *fakeAnalog) DCVolts(_ int, _ float64) float64 { return 0 }

func (f *fakeAnalog) SetProbe(ch int, x float64) { f.probe[ch&1] = x }

func (f *fakeAnalog) ProbeFactor(ch int) float64 {
	if p := f.probe[ch&1]; p >= 1 {
		return p
	}
	return 1
}

func (f *fakeAnalog) SetCoupling(ch, mode int) error { f.cpl[ch&1] = mode; return nil }

func (f *fakeAnalog) Coupling(ch int) int { return f.cpl[ch&1] }

func (f *fakeScope) Snapshot() engine.Stats {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.stats
	if f.trigCode != nil { // reflect an echoed SetTrigLevelCode so status round-trips
		s.TrigCode = *f.trigCode
	}
	return s
}

func (f *fakeScope) WithFrame(fn func(*sample.Frame)) {
	f.mu.Lock()
	fr := f.frame
	if f.frameGen != nil {
		fr = f.frameGen()
	}
	f.mu.Unlock()
	fn(fr)
}

func (f *fakeScope) SetRunning(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = &on
	f.stats.Running = on
}

func (f *fakeScope) SetNorm(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.norm = &on
	f.stats.Norm = on
}

func (f *fakeScope) SetTrigSlope(r bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.slope = &r
	f.stats.TrigRising = r
}

func (f *fakeScope) SetTrigSource(ch int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.source = &ch
	f.stats.TrigSource = ch
}

func (f *fakeScope) SetTrigLevelCode(c uint16) uint16 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c == 0 { // no level: nothing changes (board.ModelCodes)
		return 0
	}
	c = min(max(c, engine.TrigCodeMin), engine.TrigCodeMax)
	f.trigCode = &c
	return c
}

func (f *fakeScope) SetTdiv(s float64) (instrument.Timebase, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := engine.PlanTdiv(s)
	if ok {
		f.tdiv = &s
		f.stats.TdivS, f.stats.DisplayedS = b.TdivS, b.DisplayedSdivS()
	}
	return b.Timebase(), ok
}

// post sets a control of no channel.
// TRLC-LINKS: REQ-SDS-162
func post(t *testing.T, s *Server, control string, value float64) map[string]any {
	t.Helper()
	return postSet(t, s, map[string]any{"control": control, "value": value})
}

// postCh sets channel ch's control.
// TRLC-LINKS: REQ-SDS-162
func postCh(t *testing.T, s *Server, control string, ch int, value float64) map[string]any {
	t.Helper()
	return postSet(t, s, map[string]any{"control": control, "ch": ch, "value": value})
}

// postSet posts one /api/set body and returns the reply.
// TRLC-LINKS: REQ-SDS-162
func postSet(t *testing.T, s *Server, set map[string]any) map[string]any {
	t.Helper()
	body, _ := json.Marshal(set)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/set", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad json reply: %v", err)
	}
	return out
}

func getStatus(t *testing.T, s *Server) map[string]any {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	var rep map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("bad status json: %v", err)
	}
	return rep
}

// TRLC-LINKS: REQ-SDS-164
func TestStatusEndpoint(t *testing.T) {
	fs := &fakeScope{stats: engine.Stats{Frames: 5, TrigCode: 31437}}
	s := newServer(fs, nil, nil, nil)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	var rep map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep["frames"] != 5.0 {
		t.Fatalf("frames = %v", rep["frames"])
	}
	if rep["trig_volts"] != 0.0 {
		t.Fatalf("trig_volts for code 31437 = %v, want 0", rep["trig_volts"])
	}
	if tdivs := jsonAt[[]any](t, rep, "tdivs"); len(tdivs) != 33 {
		t.Fatalf("tdivs length = %d", len(tdivs))
	}
}

// TRLC-LINKS: REQ-SDS-161
func TestRootServesUI(t *testing.T) {
	s := newServer(&fakeScope{}, nil, nil, nil)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	// The page is the core's UI; it names the firmware from the caps' identity.
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`class="brand"`)) {
		t.Fatalf("root: code=%d", rec.Code)
	}
}

func (f *fakeAnalog) SetVdivV(ch int, v float64) error {
	idx, ok := analog.PlanVdiv(v)
	if !ok {
		return hal.Refuse("V/div", "not a ladder step")
	}
	return f.SetVdiv(ch, idx)
}

func (f *fakeAnalog) VdivV(int) float64 { return analog.Detents[f.idx].VdivV }

func (f *fakeAnalog) RangeV(int) float64 { return analog.Vdiv(f.idx) }

func (f *fakeAnalog) Zoom(int) int { return analog.Detents[f.idx].Zoom }

func (f *fakeAnalog) Emitted() bool { return f.set }

func (f *fakeAnalog) TrigCode(v float64, srcCh int) float64 {
	return 31437 - 911*v/f.ProbeFactor(srcCh)
}

// levelsFor is the board's levels over a test scope and front end, as the
// app wires them.
func levelsFor(sc Engine, fe Analog) Levels {
	be, ok := sc.(board.Engine)
	if !ok {
		return nil
	}
	if bf, ok := fe.(board.FrontEnd); ok {
		return board.New(be, bf)
	}
	return board.New(be, nil)
}

// A trigger level never set has no volts in the status: the page shows a dash, where
// it showed the comparator's end.
// TRLC-LINKS: REQ-SDS-098, REQ-SDS-164
func TestAnUnsetTriggerLevelHasNoVolts(t *testing.T) {
	fs := &fakeScope{}
	s := newServer(fs, nil, nil, nil)
	if v, there := getStatus(t, s)["trig_volts"]; there {
		t.Errorf("a level never set reads %v V", v)
	}
	fs.stats.TrigCode = 31437
	if v := getStatus(t, s)["trig_volts"]; v != 0.0 {
		t.Errorf("a level of 0 V reads %v", v)
	}
}
