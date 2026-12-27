// ENGMODEL-OWNER-UNIT: FU-APP-APP

package app

import (
	"os"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/simdemo/demotest"
)

// AUTO in Bus names every protocol of the catalog on this scope's records of 16384
// samples, its captures ten a second and two seconds apart.
// TRLC-LINKS: REQ-SDS-223
func TestAutoNamesEveryProtocol(t *testing.T) {
	demo, err := os.ReadFile(demoFile)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := os.ReadFile("../../profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, pace := range []time.Duration{100 * time.Millisecond, 2 * time.Second} {
		if testing.Short() && pace > time.Second {
			continue
		}
		demotest.AutoNames(t, prof, demo, pace)
	}
}

// AUTO and Auto-detect in Bus give no wrong name on the traffic that once had
// one, on this scope's records of picked samples.
// TRLC-LINKS: REQ-SDS-223
func TestBusTrafficIsNamedRight(t *testing.T) {
	demo, err := os.ReadFile(demoFile)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := os.ReadFile("../../profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	demotest.BusTraffic(t, prof, demo, 2)
}
