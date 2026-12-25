// ENGMODEL-OWNER-UNIT: FU-APP-WEB

package webscope

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-sds1000-board/analog"
	"github.com/labeth/open-sds1000dl/app/internal/board/acq"
)

// builtIn is an image switcher of a build with the images named; video is
// why its qualifier image fires on no video.
type builtIn struct {
	acq.ImageSwitcher
	qualify bool
	video   string
}

func (builtIn) HasStack() bool       { return false }
func (builtIn) HasPacket() bool      { return true }
func (builtIn) HasLine() bool        { return true }
func (builtIn) HasFrame() bool       { return true }
func (builtIn) HasStream() bool      { return false }
func (b builtIn) HasQualify() bool   { return b.qualify }
func (builtIn) HasFast() bool        { return true }
func (b builtIn) VideoFault() string { return b.video }

// The page offers the trigger types the build's images run: pulse and slope
// with the qualifier image, video where that image fires on it, the edge
// alone without it.
// TRLC-LINKS: REQ-SDS-164, REQ-SDS-011
func TestPageOffersTheImagesTriggerTypes(t *testing.T) {
	for _, c := range []struct {
		name   string
		images builtIn
		want   []string
	}{
		{"no qualifier image", builtIn{}, []string{"edge"}},
		{"a qualifier image without video", builtIn{qualify: true, video: "never fires"}, []string{"edge", "pulse", "slope"}},
		{"a qualifier image", builtIn{qualify: true}, []string{"edge", "pulse", "slope", "video"}},
	} {
		fe := analog.New(remoteSPI{}, func(time.Duration) {}, nil)
		b, ok := cmlBoard(t, fe).(*acq.Board)
		if !ok {
			t.Fatal("not the acquisition board")
		}
		b.SetImages(c.images)
		g := newGoldenEngine(goldenNative(31))
		s := New(g, fe, levelsFor(g, fe), nil, nil, WithBoard(b)).WithCaps()
		w := httptest.NewRecorder()
		webserver.New(s).Handler().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/caps", http.NoBody))
		var caps struct{ Trigger struct{ Types []string } }
		if err := json.Unmarshal(w.Body.Bytes(), &caps); err != nil {
			t.Fatalf("%s: %v: %s", c.name, err, w.Body)
		}
		if !slices.Equal(caps.Trigger.Types, c.want) {
			t.Errorf("%s: the page offers %v, want %v", c.name, caps.Trigger.Types, c.want)
		}
	}
}
