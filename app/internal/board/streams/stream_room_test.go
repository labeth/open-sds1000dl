// ENGMODEL-OWNER-UNIT: FU-APP-ENGINE

package streams

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-sds1000dl/app/internal/board/acq"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

// roomBus is a worker's bus: it counts how often the ring's memory is taken and
// given back, and refuses it with err.
type roomBus struct {
	haltBus
	taken, given int
	err          error
}

// TRLC-LINKS: REQ-SDS-035
func (b *roomBus) HoldIsolatedStreamRing() error {
	if b.err == nil {
		b.taken++
	}
	return b.err
}

// TRLC-LINKS: REQ-SDS-035
func (b *roomBus) SetIsolatedStreamPump(on bool) (bool, error) {
	if !on {
		b.given++
	}
	return true, nil
}

// TRLC-LINKS: REQ-SDS-035
func (b *roomBus) Write(uint8, uint16, uint16) error { return nil }

// TRLC-LINKS: REQ-SDS-035
func (b *roomBus) FastDrain() bool { return false }

// TRLC-LINKS: REQ-SDS-035
func (b *roomBus) BurstInto([]uint8, []uint8, int) {}

// TRLC-LINKS: REQ-SDS-035
func (b *roomBus) PopWords(uint16, []uint16, int) {}

// TRLC-LINKS: REQ-SDS-035
func (b *roomBus) ReadIsolatedStream([]byte) (uint64, int, bool, error) { return 0, 0, true, nil }

// errShort is the system's word on a scope with 8 MB to spare.
var errShort = errors.New("a stream needs 11 MB of memory, and the scope has 8 MB to spare")

// roomStreams are the decoded streams over a board on bus b with the image loader
// images, their owner serving until the test ends.
// TRLC-LINKS: REQ-SDS-018
func roomStreams(t *testing.T, b *roomBus, images *loadRecorder) (*DecodedStreams, *acq.Board) {
	t.Helper()
	capture, err := sramcapture.New(b)
	if err != nil {
		t.Fatal(err)
	}
	board := acq.New(acq.Config{Memory: capture, Panel: b})
	board.SetImages(images)
	d := NewBoardStreams(board, b, t.Logf)
	d.Attach(&ownerRecorder{})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			d.serviceDecodedRequests()
			time.Sleep(time.Millisecond)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return d, board
}

// refusedShort reports err is the refusal of a scope short of memory, which passes.
// TRLC-LINKS: REQ-SDS-018
func refusedShort(err error) bool {
	no, ok := hal.AsRefusal(err)
	return ok && no.Passes && no.Reason == errShort.Error()
}

// A page's decoded capture is refused the same way, and the events' buffer is not
// made before events come.
// TRLC-LINKS: REQ-SDS-013, REQ-SDS-035
func TestAPagesDecodedCaptureAsksForTheMemory(t *testing.T) {
	images := &loadRecorder{}
	d, b := roomStreams(t, &roomBus{}, images)
	b.SetRoomLook(func() error { return errShort })
	cfg := sramcapture.Config{Normal: true, PostWords: 16, SPI: sramcapture.SPITriggerConfig{Enabled: true, GapTicks: 938, MSB: true}}
	if _, err := d.BeginDecodedCapture(t.Context(), cfg); !refusedShort(err) || len(images.loads) != 0 {
		t.Fatalf("%v, loaded %v", err, images.loads)
	}
	b.SetRoomLook(func() error { return nil })
	if _, err := d.BeginDecodedCapture(t.Context(), cfg); hal.Passes(err) {
		t.Errorf("the memory is back: %v", err)
	}
	if len(d.decodedBuffer) != 0 {
		t.Errorf("a buffer of %d events before the first came", len(d.decodedBuffer))
	}
}
