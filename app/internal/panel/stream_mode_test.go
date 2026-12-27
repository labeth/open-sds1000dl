// ENGMODEL-OWNER-UNIT: FU-APP-PANEL

package panel

import (
	"testing"

	core "github.com/labeth/open-dso-core/engine"
)

// The BUS sheet promises no stream: the SDS1000DL+ has none.
// TRLC-LINKS: REQ-SDS-018, REQ-SDS-240
func TestNoStreamIsPromised(t *testing.T) {
	for _, proto := range []int{core.SerDMX, core.SerModbus, core.SerUART} {
		if m := (Hardware{}).StreamMode(proto, 115200, false); m != "" {
			t.Errorf("protocol %d: %q", proto, m)
		}
	}
}
