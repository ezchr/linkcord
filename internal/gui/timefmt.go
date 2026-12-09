package gui

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Times as Discord writes them in the language chosen: English with a
// 12-hour clock and the month first (moment's en "LT" and "L"), Spanish
// with a 24-hour clock and the day first.

// clockTime is the time of day: "4:12 PM", or "16:12" in Spanish.
func clockTime(t time.Time) string {
	if uiLang == "es" {
		return t.Format("15:04")
	}
	return t.Format("3:04 PM")
}

// clockTimeSeconds is clockTime with the seconds.
func clockTimeSeconds(t time.Time) string {
	if uiLang == "es" {
		return t.Format("15:04:05")
	}
	return t.Format("3:04:05 PM")
}

// shortDate is the date in numbers, unpadded as Discord's: "12/9/2026",
// or "9/12/2026".
func shortDate(t time.Time) string {
	if uiLang == "es" {
		return t.Format("2/1/2006")
	}
	return t.Format("1/2/2006")
}

var (
	monthsES = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
	daysES   = [...]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"}
)

// longDate is the date in words: "December 9, 2026", or "9 de diciembre
// de 2026".
func longDate(t time.Time) string {
	if uiLang == "es" {
		return fmt.Sprintf("%d de %s de %d", t.Day(), monthsES[t.Month()-1], t.Year())
	}
	return t.Format("January 2, 2006")
}

// weekday is the day's name.
func weekday(t time.Time) string {
	if uiLang == "es" {
		return daysES[t.Weekday()]
	}
	return t.Weekday().String()
}

// discordTimestamp is a <t:…> of a message in its style, as Discord's app
// shows it.
func discordTimestamp(t time.Time, style string) string {
	t = t.Local()
	switch style {
	case "t":
		return clockTime(t)
	case "T":
		return clockTimeSeconds(t)
	case "d":
		return shortDate(t)
	case "D":
		return longDate(t)
	case "F":
		return weekday(t) + ", " + longDate(t) + " " + clockTime(t)
	case "R":
		return relativeTime(t, time.Now())
	}
	return longDate(t) + " " + clockTime(t)
}

// relativeTime is how long from now t is, in moment's words: "in 2 hours",
// "3 days ago".
func relativeTime(t, now time.Time) string {
	d := t.Sub(now)
	future := d > 0
	s := math.Abs(d.Seconds())
	var en, es string
	switch {
	case s < 45:
		en, es = "a few seconds", "unos segundos"
	case s < 90:
		en, es = "a minute", "un minuto"
	case s < 45*60:
		n := int(math.Round(s / 60))
		en, es = fmt.Sprintf("%d minutes", n), fmt.Sprintf("%d minutos", n)
	case s < 90*60:
		en, es = "an hour", "una hora"
	case s < 22*3600:
		n := int(math.Round(s / 3600))
		en, es = fmt.Sprintf("%d hours", n), fmt.Sprintf("%d horas", n)
	case s < 36*3600:
		en, es = "a day", "un día"
	case s < 26*86400:
		n := int(math.Round(s / 86400))
		en, es = fmt.Sprintf("%d days", n), fmt.Sprintf("%d días", n)
	case s < 45*86400:
		en, es = "a month", "un mes"
	case s < 320*86400:
		n := int(math.Round(s / (30.44 * 86400)))
		en, es = fmt.Sprintf("%d months", n), fmt.Sprintf("%d meses", n)
	case s < 548*86400:
		en, es = "a year", "un año"
	default:
		n := int(math.Round(s / (365.25 * 86400)))
		en, es = fmt.Sprintf("%d years", n), fmt.Sprintf("%d años", n)
	}
	if uiLang == "es" {
		if future {
			return "dentro de " + es
		}
		return "hace " + es
	}
	if future {
		return "in " + en
	}
	return en + " ago"
}

// timestampStyle is the style letter of a <t:…:s> mention, "" when none.
func timestampStyle(mention string) string {
	m := strings.TrimSuffix(mention, ">")
	if i := strings.LastIndexByte(m, ':'); i > 2 && strings.Count(m, ":") == 2 {
		return m[i+1:]
	}
	return ""
}
