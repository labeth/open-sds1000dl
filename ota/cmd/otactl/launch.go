// ENGMODEL-OWNER-UNIT: FU-OTA-OTACTL

package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/supervisor/vxi11"
)

// launchCommand is what the vendor app runs to start the stick's boot anchor
// on vendor versions without the USB startup.sh hook (spec 01 §2.2). The
// vendor app runs SHELLCMD with system() as root, so the anchor inherits its
// /dev/Gpmc and /dev/fpga_key descriptors as the hook's child would. The
// trailing & is required: the call blocks the vendor app's SCPI thread until
// the command returns.
const launchCommand = `SHELLCMD "/usr/bin/siglent/usr/media/U-disk0/startup.sh &"`

// launchUsage is the launch command's line in the usage text. The core's
// command table has no room for a board command, so this wrapper handles it.
const launchUsage = `
THIS SCOPE
  launch [host]             start the stick's startup.sh through the vendor app
                            (SHELLCMD over VXI-11; vendor versions without the
                            USB hook). host defaults to the -tcp host.
`

// launchDial opens the VXI-11 link to the vendor app; a seam for tests.
var launchDial = vxi11.Dial

// globalFlags are the core's global flags, each of which takes a value.
var globalFlags = map[string]bool{
	"tcp": true, "nats": true, "device": true, "shelly": true, "stage": true, "timeout": true,
}

// launchArgs is a launch invocation: the instrument host and the link timeout.
type launchArgs struct {
	host    string
	timeout time.Duration
}

// parseLaunch finds the command after the global flags. It reports ok when
// the command is launch, with the host from the argument, else the -tcp (or
// OTA_TCP) host.
// TRLC-LINKS: REQ-SDS-175
func parseLaunch(args []string) (la launchArgs, ok bool, err error) {
	tcp := os.Getenv("OTA_TCP")
	timeoutS := 30
	i := 0
	for i < len(args) {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !globalFlags[name] {
			return la, false, nil // the core reports unknown flags and -h
		}
		if !hasVal {
			if i+1 >= len(args) {
				return la, false, nil
			}
			val = args[i+1]
			i++
		}
		i++
		switch name {
		case "tcp":
			tcp = val
		case "timeout":
			if n, e := strconv.Atoi(val); e == nil && n > 0 {
				timeoutS = n
			}
		}
	}
	if i >= len(args) || args[i] != "launch" {
		return la, false, nil
	}
	rest := args[i+1:]
	la.timeout = time.Duration(timeoutS) * time.Second
	switch {
	case len(rest) > 1:
		return la, true, errors.New("launch [host]: one host at most")
	case len(rest) == 1:
		la.host = rest[0]
	default:
		la.host = tcp
	}
	if h, _, e := net.SplitHostPort(la.host); e == nil {
		la.host = h
	}
	if la.host == "" {
		return la, true, errors.New("launch needs the scope's host: launch <ip>, or -tcp <ip>:<port>")
	}
	return la, true, nil
}

// launch sends launchCommand to the vendor app on host.
// TRLC-LINKS: REQ-SDS-175
func launch(la launchArgs, out io.Writer) error {
	cl, err := launchDial(la.host, la.timeout)
	if err != nil {
		return err
	}
	defer cl.Close()
	if err := cl.Send(launchCommand); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "sent to %s: %s\n", la.host, launchCommand)
	return err
}
