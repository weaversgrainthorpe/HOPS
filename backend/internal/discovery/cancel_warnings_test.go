package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Task 9.13, A13-07: a scan stopped while it still listens (Cancel, or HOPS shutting down) says only that it was
// stopped: the questions it hadn't asked yet are no fault of the network, so nothing warns of them. They are the
// scan's real ones here, with nothing sent (lan_off_test.go).
func TestAScanStoppedWhileListeningWarnsOfNothing(t *testing.T) {
	oldM, oldS, oldSn := browseMDNS, browseSSDP, snmpSweep
	t.Cleanup(func() { browseMDNS, browseSSDP, snmpSweep = oldM, oldS, oldSn })
	before := len(lanSendsRefused())
	t.Cleanup(func() { forgetRefusedFrom(before) })
	quiet := func() {
		browseMDNS = func(context.Context, hostAllowlist) ([]mdnsInstance, error) { return nil, nil }
		browseSSDP = func(context.Context, hostAllowlist) ([]ssdpDevice, error) { return nil, nil }
		snmpSweep = snmpProbeHosts
	}
	for name, at := range map[string]func(asked chan struct{}){
		"in the first step": func(asked chan struct{}) {
			browseMDNS = func(ctx context.Context, _ hostAllowlist) ([]mdnsInstance, error) {
				close(asked)
				<-ctx.Done()
				return nil, ctx.Err()
			}
		},
		"while asking for smart TVs": func(asked chan struct{}) {
			browseSSDP = func(ctx context.Context, _ hostAllowlist) ([]ssdpDevice, error) {
				close(asked)
				<-ctx.Done()
				return fetchSSDPDevices(ctx, map[string]string{"http://192.0.2.1/dev.xml": "192.0.2.1"})
			}
		},
		"while asking for printers": func(asked chan struct{}) {
			snmpSweep = func(ctx context.Context, hosts []string) ([]snmpResult, error) {
				close(asked)
				<-ctx.Done()
				return snmpProbeHosts(ctx, hosts)
			}
		},
	} {
		for how, stop := range map[string]func(o *Orchestrator, run scanfacts.Run){
			"cancelled":     func(o *Orchestrator, run scanfacts.Run) { o.Cancel(runKey(run.Token)) },
			"shutting down": func(o *Orchestrator, _ scanfacts.Run) { o.shutdownCancel() },
		} {
			t.Run(name+", "+how, func(t *testing.T) {
				quiet()
				asked := make(chan struct{})
				at(asked)
				o, _ := newLimitsOrchestrator(t)
				run, err := o.StartScan(ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
				if err != nil {
					t.Fatal(err)
				}
				select {
				case <-asked:
				case <-time.After(10 * time.Second):
					t.Fatal("the scan never got there")
				}
				stop(o, run)
				o.wg.Wait()
				d := sinkOf(t, o).snapshot()
				if d.state == StateRunning || d.state == StateComplete {
					t.Errorf("the scan is %q, want it stopped", d.state)
				}
				if len(d.warnings) != 0 {
					t.Errorf("warnings = %+v, want none", d.warnings)
				}
			})
		}
	}
}
