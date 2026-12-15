// Command otactl is the host-side controller for the open-sds OTA agents:
// the core's otactl (open-dso-core/supervisor/otactl) with this scope's
// stick layout.
//
// It talks to a device either directly over TCP (the agent's OTA_LISTEN
// fallback, default :5900) or through NATS (embedded broker via `otactl
// serve`). Point it at a device with -tcp <ip:port> or -nats <url> -device <id>.
//
// Examples:
//
//	otactl serve                                   # embedded NATS broker for the lab
//	otactl -tcp 192.168.1.209:5900 status
//	otactl -tcp 192.168.1.209:5900 probe --gpmc
//	otactl -tcp 192.168.1.209:5900 takeover --dry-run
//	otactl -tcp 192.168.1.209:5900 update-app ./app-arm
//	otactl -tcp 192.168.1.209:5900 update-agent ./agent-arm
//	otactl power -shelly 192.168.1.223 cycle
//	otactl launch 192.168.1.209                    # vendor versions without the USB hook
//
// ENGMODEL-OWNER-UNIT: FU-OTA-OTACTL
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/labeth/open-dso-core/supervisor/otactl"

	"github.com/labeth/open-sds1000dl/ota/internal/buildinfo"
)

// defaultStageDir is where uploads stage on the scope: the agent's staging
// directory on the stick (mounted at U-disk0), the one writable file system,
// as the scope's root file system, /tmp included, is read-only.
const defaultStageDir = "/usr/bin/siglent/usr/media/U-disk0/agent-slots/staging"

// TRLC-LINKS: REQ-SDS-109, REQ-SDS-110, REQ-SDS-111, REQ-SDS-112, REQ-SDS-175
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the core's otactl with this scope's launch command in front of it.
// TRLC-LINKS: REQ-SDS-175
func run(args []string, stdout, stderr io.Writer) int {
	la, ok, err := parseLaunch(args)
	if ok {
		if err == nil {
			err = launch(la, stdout)
		}
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		return 0
	}
	code := otactl.Run(args, stdout, stderr, options())
	if wantsUsage(args) {
		_, _ = fmt.Fprint(stderr, launchUsage)
	}
	return code
}

// wantsUsage reports whether the core printed its usage: no command, or -h.
// TRLC-LINKS: REQ-SDS-175
func wantsUsage(args []string) bool {
	if len(args) == 0 {
		return true
	}
	for _, a := range args {
		if a == "-h" || a == "-help" || a == "--help" {
			return true
		}
		if !strings.HasPrefix(a, "-") {
			return false
		}
	}
	return false
}

// options are the SDS1000DL+'s: its build and its stick's staging.
// TRLC-LINKS: REQ-SDS-175
func options() otactl.Options {
	return otactl.Options{
		Version:  buildinfo.String(),
		StageDir: defaultStageDir,
		StageDoc: "the stick's\n                    " + defaultStageDir,
	}
}
