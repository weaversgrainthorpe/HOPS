package api

import (
	"log/slog"
	"net/http"
	"sort"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// GET /api/also-affected (admin): who else a restart, a restore or a factory
// reset reaches, for the "Also affected" line of those confirm questions.
// Only what HOPS already keeps is read (sessions.last_used_at, the in-memory
// edit leases, the script runs it follows, which none of the three shows the
// end of); nothing about viewers is tracked. When the sign-ins can't be
// read the answer is a 500 in words, and the page says it couldn't tell.

type otherSignIn struct {
	LastActive string `json:"lastActive"` // RFC 3339
}

type editingNow struct {
	DashboardID   string `json:"dashboardId"`
	DashboardName string `json:"dashboardName"`
	// Here: the lease is this sign-in's (this browser), not another one's.
	Here bool `json:"here"`
}

type alsoAffected struct {
	OtherSignIns []otherSignIn `json:"otherSignIns"`
	Editing      []editingNow  `json:"editing"`
	// RunningScripts: the remote script runs going on now, oldest first.
	RunningScripts []helpers.RunningScript `json:"runningScripts"`
}

// liveLeases returns every live lease, by dashboard id (expired ones are forgotten).
func (s *editLeases) liveLeases() map[string]editLease {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := map[string]editLease{}
	for id, l := range s.m {
		if !l.live(now) {
			delete(s.m, id)
		} else {
			out[id] = *l
		}
	}
	return out
}

func (r *Router) handleAlsoAffected(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	session := extractSessionID(req)
	used, err := r.authService.OtherSignIns(session)
	if err != nil {
		slog.Error("couldn't read the other sign-ins", "component", "auth", "error", err)
		writeJSONError(w, "HOPS couldn't tell who else is signed in. Try again; "+plainerr.IfItKeepsHappening+".", http.StatusInternalServerError)
		return
	}
	out := alsoAffected{OtherSignIns: make([]otherSignIn, 0, len(used)), Editing: []editingNow{}, RunningScripts: r.helperRuns.Running()}
	for _, t := range used {
		out.OtherSignIns = append(out.OtherSignIns, otherSignIn{LastActive: hopstime.Stamp(t)})
	}
	live := r.leases.liveLeases()
	if len(live) > 0 {
		// A name that can't be read is sent empty (the page says so), never the id as if it were a name.
		dashes, err := r.dashboardsByID(req.Context())
		if err != nil {
			slog.Warn("couldn't read the dashboards to name the ones being edited", "component", "settings", "error", err)
		}
		for id, l := range live {
			name := ""
			if d, ok := dashes[id]; ok {
				name = dashboardLabel(d)
			}
			out.Editing = append(out.Editing, editingNow{DashboardID: id, DashboardName: name, Here: session != "" && l.session == session})
		}
		sort.Slice(out.Editing, func(i, j int) bool {
			a, b := live[out.Editing[i].DashboardID], live[out.Editing[j].DashboardID]
			if !a.since.Equal(b.since) {
				return a.since.Before(b.since)
			}
			return out.Editing[i].DashboardID < out.Editing[j].DashboardID
		})
	}
	writeJSON(w, out)
}
