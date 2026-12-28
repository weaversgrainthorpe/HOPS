//go:build windows

package main

import (
	"log/slog"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

// runAsService runs HOPS as the Windows service it was started as, until it has stopped; was is false, and nothing is
// done, when HOPS was started any other way (in a window, or by NSSM). A start that fails ends the program (os.Exit in
// run), which the service manager records as an error and answers with the service's recovery settings.
func runAsService(run func() bool) (code int, was bool) {
	is, err := svc.IsWindowsService()
	if err != nil {
		setLogLevel("info")
		slog.Warn("couldn't tell whether Windows started HOPS as a service; it goes on as in a window", "component", "service", "error", err)
		return 0, false
	}
	if !is {
		return 0, false
	}
	if err := startServiceLog(serviceLogPath); err != nil {
		if eerr := tellEventViewer(logFileProblem(err)); eerr != nil {
			slog.Warn("couldn't tell Windows's Event Viewer about the log file either", "component", "service", "error", eerr)
		}
	}
	service = newServiceLink()
	h := &serviceHandler{run: run}
	if err := svc.Run(serviceName, h); err != nil {
		slog.Error("Windows's service manager couldn't run HOPS", "component", "service", "error", err)
		return 1, true
	}
	return int(h.code), true
}

// tellEventViewer adds text to Windows's Application log, as an error from serviceName. It needs no set-up: without
// one, Event Viewer shows a line of its own above the text.
func tellEventViewer(text string) error {
	l, err := eventlog.Open(serviceName)
	if err != nil {
		return err
	}
	err = l.Error(1, text)
	if cerr := l.Close(); err == nil {
		err = cerr
	}
	return err
}

type serviceHandler struct {
	run  func() bool
	code uint32
}

// Execute is the service's life, called by svc.Run: superviseService, joined to the service manager.
func (h *serviceHandler) Execute(_ []string, asks <-chan svc.ChangeRequest, reports chan<- svc.Status) (serviceSpecific bool, code uint32) {
	events := make(chan serviceEvent)
	go func() { // ends with the program
		for a := range asks {
			switch a.Cmd {
			case svc.Stop, svc.Shutdown:
				events <- stopAsked
			case svc.Interrogate:
				events <- stateAsked
			}
		}
	}()
	tick := time.NewTicker(serviceStep)
	defer tick.Stop()
	h.code = superviseService(h.run, service, events, tick.C, func(r serviceReport) { reports <- windowsStatus(r) })
	return h.code != 0, h.code
}

// windowsStatus is r as the service manager is told it. It may be asked to stop only while it runs: Windows sends no
// stop to a service that is starting or stopping.
func windowsStatus(r serviceReport) svc.Status {
	switch r.State {
	case serviceRunning:
		return svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	case serviceStopping:
		return svc.Status{State: svc.StopPending, CheckPoint: r.Step, WaitHint: uint32(serviceHint / time.Millisecond)}
	}
	return svc.Status{State: svc.StartPending, CheckPoint: r.Step, WaitHint: uint32(serviceHint / time.Millisecond)}
}
