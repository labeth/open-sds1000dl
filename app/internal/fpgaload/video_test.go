// ENGMODEL-OWNER-UNIT: FU-APP-FPGALOAD

package fpgaload

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The checked-in qualifier images built with the sds1000cml's clock are
// known by their sums, so the scope offers no video trigger on them; images
// built from other sources than those are taken as they are.
// TRLC-LINKS: REQ-SDS-011
func TestVideoFaultNamesTheOldImages(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "fpga", "bitstreams")
	data, err := os.ReadFile(filepath.Join(dir, "images.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]struct{ Inputs string }
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	for name, inputs := range map[string]string{ // the sources those were built from
		"qualify":    "3f2507a034f501263460c8cc6b134fcd9d2eacdafa4320043b7cafa8b61cfe83",
		"qualify125": "c0eee75f418063736a7f4e965ed93a8cb52fa6570cca8a065d38332b2a37dab8",
	} {
		rbf, err := os.ReadFile(filepath.Join(dir, name+".rbf")) //nolint:gosec // G304: a test's own images
		if err != nil {
			t.Fatal(err)
		}
		old := manifest[name].Inputs == inputs
		if broken := videoFault(rbf) != ""; broken != old {
			t.Errorf("%s: video refused %v, built from the old sources %v", name, broken, old)
		}
	}
	if why := videoFault([]byte("another image")); why != "" {
		t.Errorf("another image: %s", why)
	}
}
