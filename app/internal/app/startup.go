// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

import (
	"errors"
	"time"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-sds1000-board/lcd"
	"github.com/labeth/open-sds1000dl/app/internal/fpgaload"
)

// loadGeneralImage loads the embedded general image before any SRAM register
// access, so an older image with a compatible register signature cannot keep
// stale logic running. A binary without its images (not built by make app)
// does not start.
// TRLC-LINKS: REQ-SDS-005, REQ-SDS-021
func loadGeneralImage(fd int) error {
	rbf := fpgaload.General()
	if len(rbf) == 0 {
		return errors.New("this binary embeds no FPGA image: build it with make app")
	}
	show := func(_ string, _, _ int) {}
	if fb, err := lcd.OpenFB(); err == nil {
		defer func() { _ = fb.Close() }()
		surface := lcd.NewBackBuffer()
		shown := false
		show = func(stage string, sent, total int) {
			render.DrawLoading(surface, stage, sent, total)
			if !shown || stage == "Firmware loading failed" {
				fb.Present(surface)
				shown = true
				return
			}
			// Progress, inside the real-time shift: only the stage, bar and
			// percentage rows change, a seventh of the screen to copy.
			fb.PresentRows(surface, 215, 330)
		}
	} else {
		logf("loading display unavailable: %v", err)
	}
	show("Preparing firmware", 0, 0)
	err := fpgaload.ConfigureVolatile(fd, rbf, fpgaload.Options{BitOrder: fpgaload.BitOrderReverse, Force: true, Attempts: 1, Logf: logf, Progress: func(sent, total int) {
		stage := "Transferring firmware"
		if sent == total {
			stage = "Verifying firmware"
		}
		show(stage, sent, total)
	}})
	if err != nil {
		show("Firmware loading failed", 0, 0)
		return err
	}
	show("Starting acquisition", len(rbf), len(rbf))
	return nil
}

// imageSwitcher reloads the acquisition FPGA without LCD takeover; the
// engine owner calls it between acquisitions only. The SDS1000DL+ has the
// general image and the protocol and qualifier images (packet, line, frame,
// qualify, fast); the images that need the CML+'s external SRAM (stacking,
// stream, bits) are absent (Has* false), so the board never chooses one and
// refuses the features that need it, and a load of one is refused.
// TRLC-LINKS: REQ-SDS-005, REQ-SDS-141
type imageSwitcher struct {
	fd   int
	beat func() // the owner's heartbeat; nil: none
}

// options are a reload's: the owner's heartbeat beats with every piece of the
// image shifted and every wait for the FPGA. The shift takes under a second
// alone and was 4.2 s beside a bus search, more than the supervisor waits.
// TRLC-LINKS: REQ-SDS-005, REQ-SDS-141
func (s imageSwitcher) options() fpgaload.Options {
	beat := s.beat
	if beat == nil {
		beat = func() {}
	}
	return fpgaload.Options{
		BitOrder: fpgaload.BitOrderReverse, Force: true, Attempts: 1, Logf: logf,
		Progress: func(int, int) { beat() },
		Sleep:    func(d time.Duration) { time.Sleep(d); beat() },
	}
}

// errNoImage is a load of an image the SDS1000DL+ does not have.
var errNoImage = errors.New("not on the SDS1000DL+: the image needs the external SRAM")

// TRLC-LINKS: REQ-SDS-005, REQ-SDS-141
func (s imageSwitcher) load(rbf []byte) error {
	return fpgaload.ConfigureVolatile(s.fd, rbf, s.options())
}

// TRLC-LINKS: REQ-SDS-005
func (s imageSwitcher) LoadGeneral() error { return s.load(fpgaload.General()) }

// TRLC-LINKS: REQ-SDS-141
func (imageSwitcher) LoadStack() error { return errNoImage }

// TRLC-LINKS: REQ-SDS-013
func (s imageSwitcher) LoadPacket() error { return s.load(fpgaload.Packet()) }

// TRLC-LINKS: REQ-SDS-013
func (s imageSwitcher) LoadLine() error { return s.load(fpgaload.Line()) }

// TRLC-LINKS: REQ-SDS-013
func (s imageSwitcher) LoadFrame() error { return s.load(fpgaload.Frame()) }

// TRLC-LINKS: REQ-SDS-035
func (imageSwitcher) LoadStream() error { return errNoImage }

// TRLC-LINKS: REQ-SDS-011
func (s imageSwitcher) LoadQualify() error { return s.load(fpgaload.Qualify()) }

// TRLC-LINKS: REQ-SDS-229
func (s imageSwitcher) LoadFast() error { return s.load(fpgaload.Fast()) }

// TRLC-LINKS: REQ-SDS-141
func (imageSwitcher) HasStack() bool { return false }

// TRLC-LINKS: REQ-SDS-013
func (imageSwitcher) HasPacket() bool { return len(fpgaload.Packet()) != 0 }

// TRLC-LINKS: REQ-SDS-013
func (imageSwitcher) HasLine() bool { return len(fpgaload.Line()) != 0 }

// TRLC-LINKS: REQ-SDS-013
func (imageSwitcher) HasFrame() bool { return len(fpgaload.Frame()) != 0 }

// TRLC-LINKS: REQ-SDS-035
func (imageSwitcher) HasStream() bool { return false }

// TRLC-LINKS: REQ-SDS-011
func (imageSwitcher) HasQualify() bool { return len(fpgaload.Qualify()) != 0 }

// VideoFault is why the qualifier image's video trigger never fires, "" when
// it does.
// TRLC-LINKS: REQ-SDS-011
func (imageSwitcher) VideoFault() string { return fpgaload.VideoFault() }

// TRLC-LINKS: REQ-SDS-229
func (imageSwitcher) HasFast() bool { return len(fpgaload.Fast()) != 0 }
