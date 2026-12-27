// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

import (
	"os"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/profile"

	scope "github.com/labeth/open-sds1000dl/app"
	"github.com/labeth/open-sds1000dl/app/internal/board/acq"
	cmlpanel "github.com/labeth/open-sds1000dl/app/internal/panel"
)

// The SDS1000DL+ has no external SRAM: its board holds no stream image, so
// no decoded or audio stream is wired, and the profile gives the panel the
// reason for each feature that needs it. Nothing gives one for the packets,
// which this scope decodes.
// TRLC-LINKS: REQ-SDS-010
func TestStreamFeaturesAbsentWithReasons(t *testing.T) {
	data, err := os.ReadFile("../../profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := profile.Load(data, hal.Identity{Model: scope.Model})
	if err != nil {
		t.Fatal(err)
	}
	b := &acq.Board{}
	b.SetImages(imageSwitcher{}) // as the app wires it
	if b.HasImage(acq.ImageStream) {
		t.Error("the board says it holds the stream image")
	}
	hw := cmlpanel.Hardware{Absent: p.Absent}
	if why := hw.AbsentFeature("precision"); why == "" {
		t.Error("the FPGA images have no filter, and the panel offers precision")
	}
	for _, f := range hal.Features {
		if f == "precision" { // no matter of the SRAM
			continue
		}
		if why := hw.AbsentFeature(f); !strings.Contains(why, "SRAM") {
			t.Errorf("%s: reason %q does not name the external SRAM", f, why)
		}
	}
	if why := hw.AbsentFeature("packets"); why != "" {
		t.Errorf("packets: %q", why)
	}
}
