// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A 20 ns glitch once a record at the decimated timebases, the rolling one
// among them, is in the record and
// in the picture in Peak detect, live and stopped, with one channel and with
// two, and in neither in Normal, which keeps one sample of many.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-010
func TestPeakDetectKeepsAGlitch(t *testing.T) {
	// the glitch, 90 codes high, 20 ns long, before the trigger, which ends a
	// rolling scope's short captures
	const at, length, height = -1.1234567e6, 20.0, 90.0
	r := newRecordRigOn(t, &sram{
		signal: func(_ uint32, ns float64) float64 {
			if ns >= at && ns < at+length {
				return height
			}
			return 0
		},
		extremes: func(from, to float64) (lo, hi float64) {
			if from < at+length && to > at {
				return 0, height
			}
			return 0, 0
		},
	})
	most := func(f *sample.Frame) (v uint8) {
		t := &f.Traces[0]
		for _, codes := range [][]uint8{t.Codes8, t.Min8, t.Max8} {
			for _, c := range codes[:min(len(codes), f.Len())] {
				v = max(v, c)
			}
		}
		return v
	}
	// drawn counts the picture's points of C1's colour in the upper half of the
	// plot, where nothing but the glitch is: anywhere across it, as few captures
	// reach a rolling view on a loaded computer.
	drawn := func() (n int) {
		img, err := png.Decode(bytes.NewReader([]byte(r.get("/api/screen.png"))))
		if err != nil {
			t.Fatal(err)
		}
		b := img.Bounds()
		for y := b.Dy() * 22 / 100; y < b.Dy()*40/100; y++ {
			for x := b.Dx() * 4 / 100; x < b.Dx()*925/1000; x++ {
				if yellow(img, x, y) {
					n++
				}
			}
		}
		return n
	}
	for _, chans := range []int{2, 1} {
		for _, tdiv := range []float64{1e-3, 5e-3, 20e-3} {
			for _, peak := range []bool{true, false} {
				mode := hal.Normal
				if peak {
					mode = hal.PeakDetect
				}
				old, seq := record(r), r.seq()
				roll := tdiv >= 10e-3 // AUTO rolls from there
				r.set(func(s *instrument.State) {
					s.Mode, s.TimeDivS, s.DelayS, s.Channels[1].On, s.Running = mode, tdiv, 0, chans == 2, true
				})
				for _, state := range []string{"live", "stopped"} {
					switch {
					case state == "stopped" && roll:
						r.Model.SetRunning(false)
					case state == "stopped":
						r.stop()
					}
					var got uint8
					var content sample.Content
					r.after(0, state, func(f *sample.Frame) bool {
						if f.Snapshot.TdivS != tdiv || f.Flags.Has(sample.Roll) != roll ||
							!roll && f.Status.Record.Seq < old+3 || roll && f.Seq < seq+10 {
							return false // of the setting before
						}
						got, content = most(f), f.Content
						return true
					})
					if has := got > 128+height-3; has != peak {
						t.Errorf("%d channels, %g s/div, peak detect %v, %s: the record (%v) reaches code %d", chans, tdiv, peak, state, content, got)
					}
					if n := drawn(); (n > 0) != peak {
						t.Errorf("%d channels, %g s/div, peak detect %v, %s: %d points of the glitch are drawn", chans, tdiv, peak, state, n)
					}
				}
			}
		}
	}
}

// record is the newest frame's record.
func record(r *recordRig) (id uint32) {
	r.Frames.WithFrame(func(f *sample.Frame) {
		if f != nil {
			id = f.Status.Record.Seq
		}
	})
	return id
}

// yellow says that the point is of C1's trace.
func yellow(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return r > 0x6000 && g > 0x5000 && b < r/2 && g > r/3*2 // not the trigger lines' orange
}

// Precision asked for by a saved setup or a host is refused in words, and the scope goes
// on in the mode before.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-010
func TestPrecisionAskedForGoesBack(t *testing.T) {
	r := newRecordRigOn(t, &sram{
		signal:   func(uint32, float64) float64 { return 0 },
		extremes: func(float64, float64) (lo, hi float64) { return 0, 0 },
	})
	said := make(chan string, 16)
	r.Model.OnRefused(func(err error) {
		select {
		case said <- err.Error():
		default:
		}
	})
	r.set(func(s *instrument.State) { s.Mode, s.Precision, s.PrecisionRateHz = hal.HighRes, true, 31.25e6 })
	seq := r.seq()
	r.after(seq+2, "captures go on", func(*sample.Frame) bool { return true })
	select {
	case why := <-said:
		if !strings.Contains(why, "filter") {
			t.Errorf("said %q", why)
		}
	default:
		t.Error("nothing said")
	}
	if s := r.Model.State(); s.Precision {
		t.Errorf("the mode stays %v, precision %v", s.Mode, s.Precision)
	}
}
