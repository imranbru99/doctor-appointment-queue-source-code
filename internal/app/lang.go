package app

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

func init() {
	platform.Translate = tr
	platform.LangFuncs = funcs
}

// tr finds a phrase in the dictionary. English phrases are their own keys.
func tr(lang, s string) string {
	if lang == "bn" {
		if v, ok := bangla[s]; ok {
			return v
		}
	}
	return s
}

// say translates a phrase with values. Numbers get the digits of the language.
func say(lang, s string, args ...any) string {
	for i, a := range args {
		switch v := a.(type) {
		case int, int64, float64:
			args[i] = num(lang, v)
		case nil:
			args[i] = ""
		}
	}
	if len(args) == 0 {
		return tr(lang, s)
	}
	return fmt.Sprintf(tr(lang, s), args...)
}

var toBangla = strings.NewReplacer("0", "০", "1", "১", "2", "২", "3", "৩", "4", "৪", "5", "৫", "6", "৬", "7", "৭", "8", "৮", "9", "৯")
var toASCII = strings.NewReplacer("০", "0", "১", "1", "২", "2", "৩", "3", "৪", "4", "৫", "5", "৬", "6", "৭", "7", "৮", "8", "৯", "9")

func digits(lang, s string) string {
	if lang == "bn" {
		return toBangla.Replace(s)
	}
	return s
}

func num(lang string, n any) string { return digits(lang, Row{"n": n}.S("n")) }

var (
	monthsBn = []string{"জানুয়ারি", "ফেব্রুয়ারি", "মার্চ", "এপ্রিল", "মে", "জুন", "জুলাই", "আগস্ট", "সেপ্টেম্বর", "অক্টোবর", "নভেম্বর", "ডিসেম্বর"}
	weekEn   = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	weekBn   = []string{"রবিবার", "সোমবার", "মঙ্গলবার", "বুধবার", "বৃহস্পতিবার", "শুক্রবার", "শনিবার"}
)

func at(unix int64) time.Time { return time.Unix(unix, 0).In(platform.Zone) }
func dayOf(unix int64) string { return at(unix).Format("2006-01-02") }
func today() string           { return dayOf(platform.Now()) }

func addDays(day string, n int) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

// unixAt turns a day and minutes after midnight into a moment.
func unixAt(day string, minute int64) int64 {
	t, _ := time.ParseInLocation("2006-01-02", day, platform.Zone)
	return t.Unix() + minute*60
}

// clock writes a time of day the way people say it.
func clock(lang string, minute int64) string {
	h, m := minute/60%24, minute%60
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	if lang != "bn" {
		half := "am"
		if h >= 12 {
			half = "pm"
		}
		return fmt.Sprintf("%d:%02d %s", h12, m, half)
	}
	part := "রাত"
	switch {
	case h >= 4 && h < 6:
		part = "ভোর"
	case h >= 6 && h < 12:
		part = "সকাল"
	case h >= 12 && h < 15:
		part = "দুপুর"
	case h >= 15 && h < 18:
		part = "বিকাল"
	case h >= 18 && h < 20:
		part = "সন্ধ্যা"
	}
	return part + " " + digits("bn", fmt.Sprintf("%d:%02d", h12, m))
}

func clockAt(lang string, unix int64) string {
	if unix == 0 {
		return "–"
	}
	t := at(unix)
	return clock(lang, int64(t.Hour()*60+t.Minute()))
}

func dayName(lang, day string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	if lang == "bn" {
		return weekBn[t.Weekday()] + ", " + digits("bn", strconv.Itoa(t.Day())) + " " + monthsBn[t.Month()-1]
	}
	return t.Format("Monday, 2 January")
}

func dateText(lang string, unix int64) string {
	if unix == 0 {
		return "–"
	}
	t := at(unix)
	if lang == "bn" {
		return digits("bn", strconv.Itoa(t.Day())) + " " + monthsBn[t.Month()-1] + " " + digits("bn", strconv.Itoa(t.Year()))
	}
	return t.Format("2 Jan 2006")
}

func dayText(lang, day string) string {
	if day == "" {
		return "–"
	}
	return dateText(lang, unixAt(day, 720))
}

func ago(lang string, unix int64) string {
	if unix == 0 {
		return tr(lang, "never")
	}
	d := platform.Now() - unix
	switch {
	case d < 60:
		return tr(lang, "just now")
	case d < 3600:
		return say(lang, "%s min ago", d/60)
	case d < 86400:
		return say(lang, "%s h ago", d/3600)
	case d < 60*86400:
		return say(lang, "%s days ago", d/86400)
	}
	return dateText(lang, unix)
}

func cash(lang string, n any) string { return digits(lang, platform.Money(n)) }

// pick returns the Bangla version of a column when the reader uses Bangla and there is one.
func pick(lang string, r Row, k string) string {
	if v := r.S(k + "_bn"); lang == "bn" && v != "" {
		return v
	}
	return r.S(k)
}

func funcs(lang string) template.FuncMap {
	n64 := func(v any) int64 { return Row{"n": v}.I("n") }
	return template.FuncMap{
		"lang":     func() string { return lang },
		"t":        func(s string, args ...any) string { return say(lang, s, args...) },
		"num":      func(n any) string { return num(lang, n) },
		"money":    func(n any) string { return cash(lang, n) },
		"taka":     func(n any) string { return strconv.FormatFloat(float64(n64(n))/100, 'f', -1, 64) },
		"ago":      func(n any) string { return ago(lang, n64(n)) },
		"date":     func(n any) string { return dateText(lang, n64(n)) },
		"datetime": func(n any) string { return dateText(lang, n64(n)) + ", " + clockAt(lang, n64(n)) },
		"clock":    func(n any) string { return clockAt(lang, n64(n)) },
		"minute":   func(n any) string { return clock(lang, n64(n)) },
		"hhmm":     func(n any) string { return fmt.Sprintf("%02d:%02d", n64(n)/60, n64(n)%60) },
		"day":      func(d string) string { return dayName(lang, d) },
		"dayshort": func(d string) string { return dayText(lang, d) },
		"weekday":  func(n any) string { return weekday(lang, n64(n)) },
		"pick":     func(r Row, k string) string { return pick(lang, r, k) },
		"mins":     func(sec any) string { return say(lang, "%s min", (n64(sec)+30)/60) },
		"seq":      func(n int) []int { return make([]int, n) },
		"status":   func(s string) string { return tr(lang, statusName[s]) },
	}
}

func weekday(lang string, n int64) string {
	if lang == "bn" {
		return weekBn[n%7]
	}
	return weekEn[n%7]
}

// statusName holds the words for the state of a serial.
var statusName = map[string]string{
	"booked": "Booked", "arrived": "Waiting", "called": "Called", "in_room": "With the doctor", "done": "Seen", "skipped": "Skipped", "no_show": "Did not come", "cancelled": "Cancelled",
	"planned": "Not started", "open": "Running", "paused": "Break", "ended": "Finished",
	"new": "New patient", "follow": "Follow-up", "report": "Report showing",
	"cash": "Cash", "bkash": "bKash", "nagad": "Nagad", "card": "Card",
	"online": "Online", "phone": "By phone", "walkin": "Walk-in",
	"ready": "To send by hand", "queued": "In the queue", "sending": "Sending", "sent": "Sent", "failed": "Failed", "expired": "Too late to send",
}
