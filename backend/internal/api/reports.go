package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// One report after an upgrade or a restore (round 29; store/report.go): the notice says what happened in one line,
// its list is the report (behind Show the report, with Download), and the same report is written as plain text to a
// file in the reports folder of HOPS's data folder when the start that made it has said everything it has to say.
// The file is HOPS's own (store.ReportsFolder is a name HOPS knows); backups don't carry it: a backup holds the data
// and its pictures, and the report is in the data as well (its notice), so a restore shows it again without its file.

// reportWhat names a report's file and its download ("hops-upgrade-report-…").
func reportWhat(n store.ShownNotice) string {
	if n.Kind == store.RestoreReportKind {
		return "restore report"
	}
	return "upgrade report"
}

// reportFileName is the name report n's file in the reports folder has, or would have: a file HOPS keeps for itself,
// so its time is UTC with a Z (hopstime.FileStamp, as the backups folder's; tenet 13, Task 5.A8b W11):
// "hops-restore-report-2026-12-22_03-47-58Z.txt".
func reportFileName(n store.ShownNotice) string {
	if n.ReportFile != "" {
		return n.ReportFile
	}
	return "hops-" + strings.ReplaceAll(reportWhat(n), " ", "-") + "-" + hopstime.FileStamp(time.UnixMilli(n.RaisedAt)) + ".txt"
}

// reportDownloadName is Download's name for report n: a download, so in the HOPS time zone as the screen shows it
// (hopstime.DownloadName: "hops-restore-report-2026-12-22-044758.txt").
func reportDownloadName(n store.ShownNotice) string {
	return hopstime.DownloadName(reportWhat(n), "txt", time.UnixMilli(n.RaisedAt), true, "report")
}

// reportsWhere is the reports folder, as the reader knows it, and where to find it (R5; review r28-29, R29-7).
const reportsWhere = "the reports folder of HOPS's data folder " + plainerr.DataFolderWhere

// withReportFile ends report w's words with what it says about its file: where it is, that it couldn't be saved
// there (a warning: the report on screen is whole, and Download keeps a copy), or that it is no longer there.
func (r *Router) withReportFile(w *notice, n store.ShownNotice) {
	if why, failed := r.reportUnwritten[n.ID]; failed {
		w.Level = "warning"
		w.Text += " HOPS couldn't save this report as a file in " + reportsWhere + ": " + plainerr.Reason(why) +
			". The report here is whole: to keep a copy, click Download. HOPS tries to save it again when it next starts."
		return
	}
	if n.ReportFile == "" {
		n.ReportFile = r.reportNameUnkept[n.ID] // written, but its name couldn't be kept with it
	}
	if n.ReportFile == "" {
		return // written when this start has said everything (writeReports)
	}
	w.ReportFile = n.ReportFile
	switch _, err := os.Stat(filepath.Join(r.config.DataDir, store.ReportsFolder, n.ReportFile)); {
	case err == nil:
		w.Text += " The same report is in the file " + plainerr.Quoted(n.ReportFile) + ", in " + reportsWhere + "."
	case errors.Is(err, fs.ErrNotExist):
		w.Text += " The report's file " + plainerr.Quoted(n.ReportFile) + " is no longer in " + reportsWhere +
			". To keep a copy, click Download."
	default:
		logRaw("reports: couldn't look for a report's file", err, "file", n.ReportFile)
		w.Text += " HOPS couldn't look for the report's file " + plainerr.Quoted(n.ReportFile) + " in " + reportsWhere + " (" +
			plainerr.LogsHaveReason + "). To keep a copy, click Download."
	}
}

// reportText is report w as plain text, in the words the page shows: the lead, then each group under its heading and
// in it each topic under its own, one line each; every moment as the page shows it (controller, 2026-12-08, R29-3): the one formatter's words in the
// Date and time style (style), in the HOPS time zone, to the minute, a backup's time with its seconds; no zone name.
func reportText(w notice, style string) string {
	var b strings.Builder
	b.WriteString(withMoments(w.Text, w.At, w.AtText, w.BackupAt, w.BackupAtText, style))
	b.WriteString("\n")
	group, topic := "", ""
	for _, l := range w.Lines { // in the order the page shows them (store.SortLines)
		if l.Group != group {
			b.WriteString("\n" + store.LineGroupHeadings[l.Group] + "\n")
			group, topic = l.Group, ""
		}
		if l.Topic != topic {
			b.WriteString("\n  " + l.Topic + "\n")
			topic = l.Topic
		}
		b.WriteString("  - " + withMoments(l.Text, l.At, l.AtText, l.BackupAt, l.BackupAtText, style) + "\n")
	}
	return b.String()
}

// withMoments puts each moment the words carry a mark for in its place, as the page puts it (withLocalTime,
// withBackupTime): the moment to the minute, a backup's with its seconds, in style (hopstime.FormatMoment).
func withMoments(text, at, atText, backupAt, backupAtText, style string) string {
	for _, m := range [][3]string{{at, atText, hopstime.ShapeDateTime}, {backupAt, backupAtText, hopstime.ShapeDateTimeSeconds}} {
		if m[0] == "" || m[1] == "" {
			continue
		}
		// HOPS made the moment (hopstime.Stamp), so it always reads back; were it not to, the mark would stay rather
		// than a wrong moment.
		if t, ok := hopstime.Parse(m[0]); ok {
			text = strings.ReplaceAll(text, m[1], hopstime.FormatMoment(t, m[2], style))
		}
	}
	return text
}

// writeReports writes each report that has no file yet to the reports folder, and keeps its name with it; one that
// can't be written is said in its notice (withReportFile) and logged, and tried again at the next start. Called at
// start, after start-up's notices are raised, before HOPS serves.
func (r *Router) writeReports() {
	ctx := context.Background()
	stored, err := store.ListNotices(ctx, r.storeDB)
	if err != nil {
		logRaw("reports: couldn't read the notices to write their reports", err) // the page says notices are unreadable
		return
	}
	if r.reportUnwritten == nil {
		r.reportUnwritten, r.reportNameUnkept = map[int64]error{}, map[int64]string{}
	}
	for _, n := range stored {
		if !n.Report || n.ReportFile != "" {
			continue
		}
		name := reportFileName(n)
		if err := writeReportFile(filepath.Join(r.config.DataDir, store.ReportsFolder), name,
			reportText(r.wireStored(n, time.Now()), r.settings.Text(settings.KeyDisplayDateStyle))); err != nil {
			slog.Error("reports: couldn't write a report's file; its notice says so", "component", "upgrade", "file", name,
				"error", err)
			r.reportUnwritten[n.ID] = err
			continue
		}
		if err := store.SetReportFile(ctx, r.storeDB, n.ID, name); err != nil {
			slog.Error("reports: wrote a report's file but couldn't keep its name; the next start writes it again",
				"component", "upgrade", "file", name, "error", err)
			r.reportNameUnkept[n.ID] = name
		}
	}
}

// writeReportFile writes text to dir/name whole or not at all (a temporary file renamed into place).
func writeReportFile(dir, name, text string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, "."+name+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(text)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, filepath.Join(dir, name))
	}
	if werr != nil {
		if rerr := os.Remove(tmp); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			slog.Warn("reports: couldn't remove a report's unfinished file", "component", "upgrade", "file", tmp, "error", rerr)
		}
		return werr
	}
	return nil
}

// serveReport serves GET /api/notices/{id}/report: report id as plain text, named as its file (Download).
func (r *Router) serveReport(w http.ResponseWriter, req *http.Request, id string) {
	num, ok := strings.CutPrefix(id, storedNoticePrefix)
	n64, err := strconv.ParseInt(num, 10, 64)
	if !ok || err != nil {
		writeJSONError(w, noticeGoneText, http.StatusNotFound)
		return
	}
	stored, err := store.ListNotices(req.Context(), r.storeDB)
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't download the report: HOPS couldn't read its notices",
			plainerr.TryAgain, err, "notice", id)
		return
	}
	for _, n := range stored {
		if n.ID != n64 || !n.Report {
			continue
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", reportDownloadName(n)))
		w.Header().Set("Cache-Control", "no-store")
		if _, err := w.Write([]byte(reportText(r.wireStored(n, time.Now()), r.settings.Text(settings.KeyDisplayDateStyle)))); err != nil {
			slog.Warn("reports: the report's download stopped", "component", "api", "notice", id, "error", err)
		}
		return
	}
	writeJSONError(w, noticeGoneText, http.StatusNotFound)
}
