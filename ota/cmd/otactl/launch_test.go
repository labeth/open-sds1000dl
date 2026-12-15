// ENGMODEL-OWNER-UNIT: FU-OTA-OTACTL

package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/supervisor/vxi11"
)

// The launch command is the vendor app's shell command for the stick's boot
// anchor, backgrounded so the vendor app's SCPI thread returns.
// TRLC-LINKS: REQ-SDS-175
func TestLaunchCommandIsTheSticksAnchor(t *testing.T) {
	if launchCommand != `SHELLCMD "/usr/bin/siglent/usr/media/U-disk0/startup.sh &"` {
		t.Fatalf("launch command %q", launchCommand)
	}
}

// launch takes its host from the argument, else from -tcp, with the global
// flags in either form in front of it; other commands pass to the core.
// TRLC-LINKS: REQ-SDS-175
func TestParseLaunch(t *testing.T) {
	t.Setenv("OTA_TCP", "")
	for _, c := range []struct {
		args    []string
		ok      bool
		host    string
		timeout time.Duration
		err     bool
	}{
		{args: []string{"launch", "10.0.0.5"}, ok: true, host: "10.0.0.5", timeout: 30 * time.Second},
		{args: []string{"-tcp", "10.0.0.6:5900", "launch"}, ok: true, host: "10.0.0.6", timeout: 30 * time.Second},
		{args: []string{"-tcp=10.0.0.6:5900", "-timeout", "5", "launch", "10.0.0.7"}, ok: true, host: "10.0.0.7", timeout: 5 * time.Second},
		{args: []string{"launch"}, ok: true, err: true},
		{args: []string{"launch", "a", "b"}, ok: true, err: true},
		{args: []string{"-tcp", "10.0.0.6:5900", "status"}},
		{args: []string{"-h"}},
		{args: nil},
	} {
		la, ok, err := parseLaunch(c.args)
		if ok != c.ok || (err != nil) != c.err {
			t.Errorf("%q: ok=%v err=%v", c.args, ok, err)
			continue
		}
		if ok && !c.err && (la.host != c.host || la.timeout != c.timeout) {
			t.Errorf("%q: host %q timeout %v, want %q %v", c.args, la.host, la.timeout, c.host, c.timeout)
		}
	}
}

// A launch that cannot reach the vendor app fails with the reason.
// TRLC-LINKS: REQ-SDS-175
func TestLaunchReportsDialFailure(t *testing.T) {
	old := launchDial
	t.Cleanup(func() { launchDial = old })
	var gotHost string
	launchDial = func(host string, _ time.Duration) (*vxi11.Client, error) {
		gotHost = host
		return nil, errors.New("connection refused (test)")
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"launch", "10.0.0.5"}, &out, &errOut); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if gotHost != "10.0.0.5" || !strings.Contains(errOut.String(), "connection refused") {
		t.Errorf("host %q stderr %q", gotHost, errOut.String())
	}
}
