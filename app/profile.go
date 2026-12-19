// ENGMODEL-OWNER-UNIT: FU-APP-APP

// Package scope is the SDS1000DL+'s data sheet as the core reads it: its
// profile (profile.yaml), embedded so the app carries the one the tests
// check against its constants.
package scope

import (
	_ "embed"
	"os"
	"strings"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/profile"
	"github.com/labeth/open-sds1000dl/app/internal/sramcapture"
)

//go:embed profile.yaml
var profileYAML []byte

// Model is the product this app runs on, as its identity, profile variant
// and *IDN? name it: the SDS1000DL+ family (its models differ in bandwidth
// only).
const Model = "SDS1000DL+"

// Profile is the scope's profile for the unit id names. Its sample rates
// are the build's (sramcapture.SampleRateHz: the encode clock is chosen at
// build time; twice it for one channel, the one-channel mode), whatever
// profile.yaml lists.
// TRLC-LINKS: REQ-SDS-010, REQ-SDS-293
func Profile(id hal.Identity) (hal.Profile, error) {
	p, err := profile.Load(profileYAML, id)
	if err != nil {
		return p, err
	}
	for i := range p.Rates {
		p.Rates[i].SamplesPerS = sramcapture.SampleRateHz
		if p.Rates[i].MaxChannels == 1 {
			p.Rates[i].SamplesPerS *= 2
		}
	}
	return p, nil
}

// systemInfo is the vendor's unit record on the internal flash.
const systemInfo = "/usr/bin/siglent/usr/system/system_info.dat"

// Identity is the unit this app runs on: a Siglent SDS1000DL+ with its
// serial.
// TRLC-LINKS: REQ-SDS-010
func Identity() hal.Identity {
	return hal.Identity{Vendor: "Siglent", Model: Model, Serial: UnitSerial()}
}

// UnitSerial is the unit's serial number, best effort: it lives in the
// vendor's system_info.dat as printable ASCII starting "SDS" (its exact
// offset is not pinned); SDS00000000000 when it cannot be read.
// TRLC-LINKS: REQ-SDS-010, REQ-SDS-024
func UnitSerial() string {
	if b, err := os.ReadFile(systemInfo); err == nil {
		run := []byte{}
		for _, c := range b {
			if c >= 0x20 && c < 0x7f {
				run = append(run, c)
				if len(run) >= 14 && strings.HasPrefix(string(run), "SDS") {
					return string(run)
				}
			} else {
				run = run[:0]
			}
		}
	}
	return "SDS00000000000"
}
