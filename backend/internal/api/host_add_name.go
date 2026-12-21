package api

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"slices"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Signing in on the "HOPS didn't open" page to add its name (Task 5.A5d; owner, 2026-12-20: "yes - sign in on
// the refusal page to add the name"). Some setups have no address the admin can open: HOPS in Docker reached only
// through a proxy container, or Listen on "This computer only" behind a proxy on a computer with no screen. There
// the page's address links can't help, so the page offers the admin a sign-in that adds the name they came by.
//
// What keeps it safe:
//   - The name added is the request's own Host, as the check reads it (requestName, HostNameEntry): never a value
//     from the form, so the form can't add any other name.
//   - The password is checked by HOPS's one sign-in (Router.signIn): the same limit with the same counts as
//     /api/auth/login (a guess here counts there, and the other way round), the same words, the same session.
//   - A HOPS whose admin has no password of their own yet (the fresh install's, which everyone knows) never offers
//     the form, and the endpoint refuses (store.NoPasswordYet); so does a HOPS whose upgrade failed, which changes
//     nothing until it is fixed.
//   - It answers only POST, only for a name HOPS doesn't know (HostCheck.Front); by a name HOPS knows, the path is
//     the normal router's, where nothing claims it (a 404).
//   - No form token. The page and its post share the unknown name's origin, so a page from another website that
//     points its name at HOPS (DNS rebinding) is that same origin and could read any token the page carried. The
//     only thing a forged post can do is spend sign-in tries, which the shared limit already bounds.

const (
	// addNamePath is where the page's form posts: under /api/auth/, which no route or page of HOPS uses, so by a
	// name HOPS knows it is a 404.
	addNamePath = "/api/auth/add-name"
	// addNameBodyCap bounds the form's body: the password only (at most 72 bytes, sent encoded) and the page's
	// hidden user name for password managers.
	addNameBodyCap int64 = 1 << 10
)

// addOffer is what the refusal page offers for adding its name.
type addOffer struct {
	Form    bool   // the sign-in that adds the name is offered
	Name    string // the name it adds: the request's own
	Problem string // why the last try didn't add it (the sign-in's words, or the save's)
	Note    string // why there is no form here, and what to do instead
	status  int    // the answer's status when the form isn't offered to a post (0: 421)
}

// nameAdder is the refusal page's sign-in that adds its name (Router: HOPS's own server).
type nameAdder interface {
	offer(r *http.Request, name string) addOffer
	add(w http.ResponseWriter, r *http.Request, name string)
}

// The page's words (plain words, R4; R29: what is wrong, what it did, what to do and where).
const (
	addNameSafeModeNote = "HOPS can't start right now, so this page can't add the name. Open HOPS by its address (step 1) to see why."
	addNameNoPassword   = "This HOPS has no password yet, so this page can't add the name. Open HOPS by its address first (step 1) and sign in to set it up."
	addNameUpgradeNote  = "HOPS couldn't finish its upgrade, so this page can't add the name now. Open HOPS by its address (step 1) and sign in to see what to do."
	addNameUncheckable  = "HOPS couldn't check its sign-in just now, so this page can't add the name. Reload the page to try again; " + plainerr.IfItKeepsHappeningWithLogFile + "."
	addNameUnreadable   = "HOPS couldn't read what this page sent, so you aren't signed in and nothing was added. Reload the page and try again."
	addNameSaveFailed   = "Couldn't add %s. Nothing was added and you aren't signed in. Try again; " + plainerr.IfItKeepsHappeningWithLogFile + "."
	addNameNotInUse     = "HOPS saved %s in %s, but couldn't start using it yet, so you aren't signed in. Restart HOPS on the computer it runs on, then open %s again."
)

// routerNameAdder is HOPS's own server's nameAdder.
type routerNameAdder struct{ r *Router }

// offer: the form, for a name the list can take, unless the admin has no password yet, the upgrade failed, or
// HOPS couldn't check.
func (a routerNameAdder) offer(req *http.Request, name string) addOffer {
	entry, err := settings.HostNameEntry(name)
	if err != nil {
		return addOffer{} // not a name the list can take: the steps above are all there is
	}
	r := a.r
	if r.upgrade.Failed {
		return addOffer{Note: addNameUpgradeNote, status: http.StatusForbidden}
	}
	none, err := store.NoPasswordYet(req.Context(), r.storeDB)
	if err != nil {
		slog.Error("HOPS couldn't check its sign-in for the page for a name it doesn't know", "component", "auth", "error", err)
		return addOffer{Note: addNameUncheckable, status: http.StatusInternalServerError}
	}
	if none {
		return addOffer{Note: addNameNoPassword, status: http.StatusForbidden}
	}
	return addOffer{Form: true, Name: entry}
}

// add is the page's form: the sign-in, then the request's own name added to Other names for HOPS (at once, all
// or nothing), then the admin signed in by that name, and the browser sent to / there.
func (a routerNameAdder) add(w http.ResponseWriter, req *http.Request, name string) {
	r := a.r
	links := r.hosts.links(req)
	o := a.offer(req, name)
	if !o.Form {
		status := o.status
		if status == 0 {
			status = http.StatusMisdirectedRequest
		}
		writeUnknownNamePage(w, req, status, name, links, o)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, addNameBodyCap)
	result, lifetimeHours, refused := r.signIn(req, func() (string, *signInRefusal) {
		if err := req.ParseForm(); err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return "", &signInRefusal{http.StatusRequestEntityTooLarge, signInTooLongText, false}
			}
			return "", &signInRefusal{http.StatusBadRequest, addNameUnreadable, false}
		}
		return req.PostForm.Get("password"), nil // the body only: never the address's query
	})
	if refused != nil {
		o.Problem = refused.words
		writeUnknownNamePage(w, req, refused.status, name, links, o)
		return
	}
	// Signed in, but nothing is sent to the browser until the name is in use: a save that fails ends the sign-in,
	// whose key never left HOPS.
	names := r.settings.HostNames()
	if !slices.Contains(names, o.Name) {
		names = append(names, o.Name)
	}
	if _, err := r.settings.SetHostNames(req.Context(), names); err != nil {
		slog.Error("HOPS couldn't add a name to Other names for HOPS from the page for a name it doesn't know; nothing was added",
			"component", "settings", "name", o.Name, "error", err)
		r.endPageSignIn(result.SessionID)
		o.Problem = fmt.Sprintf(addNameSaveFailed, o.Name)
		writeUnknownNamePage(w, req, http.StatusInternalServerError, name, links, o)
		return
	}
	if !r.hosts.Known(req.Host, req.RemoteAddr) {
		// Saved, but the settings couldn't be read back, so the running HOPS still uses the names it had.
		slog.Error("a name added from the page for a name HOPS doesn't know was saved, but HOPS isn't using it yet",
			"component", "settings", "name", o.Name)
		r.endPageSignIn(result.SessionID)
		o.Form, o.Problem = false, fmt.Sprintf(addNameNotInUse, o.Name, otherNamesPlace, o.Name)
		writeUnknownNamePage(w, req, http.StatusInternalServerError, name, links, o)
		return
	}
	r.hosts.forget(o.Name)
	slog.Info("HOPS added a name to Other names for HOPS from the page it shows for a name it doesn't know, after the admin signed in there",
		"component", "settings", "name", o.Name)
	if err := r.sessionCookies(w, req, result.SessionID, lifetimeHours); err != nil {
		slog.Error("HOPS added the name from the page for a name it doesn't know, but couldn't sign the admin in there",
			"component", "auth", "name", o.Name, "error", err)
		r.endPageSignIn(result.SessionID)
		writeNameAddedNotSignedIn(w, o.Name)
		return
	}
	http.Redirect(w, req, "/", http.StatusSeeOther)
}

// endPageSignIn ends a sign-in the page made but never handed to the browser. If HOPS can't end it, no one holds
// its key, so it can't be used, and it runs out by itself.
func (r *Router) endPageSignIn(sessionID string) {
	if err := r.authService.Logout(sessionID); err != nil {
		slog.Warn("HOPS couldn't end a sign-in the page for a name it doesn't know made; no browser was given it, so no one can use it",
			"component", "auth", "error", err)
	}
}

// nameAddedPage: the name was added, but HOPS couldn't sign the admin in (its cookies couldn't be made).
var nameAddedPage = template.Must(template.New("name-added").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>HOPS knows this name now</title>
<style>
` + pageStyleForNames + `
</style></head>
<body><main>
<h1>HOPS knows {{.Name}} now</h1>
<p class="bad" role="alert">HOPS added {{.Name}} to {{.Place}}, but couldn't sign you in.</p>
<p><a href="/">Open HOPS</a> and sign in there. If it keeps happening, HOPS's log says why.</p>
</main></body></html>
`))

// writeNameAddedNotSignedIn writes nameAddedPage (500: the sign-in failed).
func writeNameAddedNotSignedIn(w http.ResponseWriter, name string) {
	unknownNameHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	if err := nameAddedPage.Execute(w, map[string]any{"Name": name, "Place": otherNamesPlace}); err != nil {
		slog.Warn("couldn't write the page for a name added without a sign-in", "component", "api", "error", err)
	}
}
