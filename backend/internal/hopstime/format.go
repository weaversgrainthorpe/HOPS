package hopstime

import (
	"fmt"
	"time"
)

// The shapes of a moment (the browser's DateShape) and the Date and time style's values (settings.DateStyle…).
const (
	ShapeDate            = "date"            // 18 Nov 2026
	ShapeDateTime        = "dateTime"        // 18 Nov 2026, 14:02
	ShapeTime            = "time"            // 14:02
	ShapeTimeSeconds     = "timeSeconds"     // 14:02:33 (the log viewer only)
	ShapeDateTimeSeconds = "dateTimeSeconds" // 18 Nov 2026, 14:02:33 (the log viewer and a backup's time)
)

var monthWords = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// FormatMoment is a moment in one of the shapes and the Date and time style ("named", "numeric", "iso", "us"; any
// other reads as "named"), in the HOPS time zone, as the page shows it: for text HOPS writes for the reader away from
// the page, in the page's own words (a report's file: controller, 2026-12-08, review r28-29 R29-3).
//
// Twin of the browser's formatDate (frontend/src/lib/utils/dateTime.ts); shared cases:
// backend/internal/hopstime/testdata/date_time_cases.json.
func FormatMoment(t time.Time, shape, style string) string {
	switch style {
	case "numeric", "iso", "us":
	default:
		style = "named"
	}
	t = t.In(Zone())
	switch shape {
	case ShapeDate:
		return datePart(t, style)
	case ShapeTime:
		return timePart(t, style, false)
	case ShapeTimeSeconds:
		return timePart(t, style, true)
	case ShapeDateTimeSeconds:
		return datePart(t, style) + joiner(style) + timePart(t, style, true)
	}
	return datePart(t, style) + joiner(style) + timePart(t, style, false)
}

func datePart(t time.Time, style string) string {
	switch style {
	case "numeric":
		return fmt.Sprintf("%02d/%02d/%d", t.Day(), int(t.Month()), t.Year())
	case "iso":
		return fmt.Sprintf("%d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
	case "us":
		return fmt.Sprintf("%s %d, %d", monthWords[t.Month()-1], t.Day(), t.Year())
	}
	return fmt.Sprintf("%d %s %d", t.Day(), monthWords[t.Month()-1], t.Year())
}

func timePart(t time.Time, style string, seconds bool) string {
	s := ""
	if seconds {
		s = fmt.Sprintf(":%02d", t.Second())
	}
	if style == "us" {
		h, half := t.Hour()%12, "AM"
		if h == 0 {
			h = 12
		}
		if t.Hour() >= 12 {
			half = "PM"
		}
		return fmt.Sprintf("%d:%02d%s %s", h, t.Minute(), s, half)
	}
	return fmt.Sprintf("%02d:%02d%s", t.Hour(), t.Minute(), s)
}

// joiner is between the date and the time: "18 Nov 2026, 14:02", "18/11/2026 14:02".
func joiner(style string) string {
	if style == "named" || style == "us" {
		return ", "
	}
	return " "
}
