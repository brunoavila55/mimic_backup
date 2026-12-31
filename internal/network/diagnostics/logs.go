package diagnostics

import (
	"regexp"
	"strings"
	"time"
)

// entry is one line of the log, still not masked.
type entry struct {
	at              time.Time
	topics, message string
	wrapped         bool // the message came in more than one line
}

var (
	logLine   = regexp.MustCompile(`(?i)^\s*(?:(\d{4}-\d{2}-\d{2}|\d{2}-\d{2}|[a-z]{3}/\d{2}(?:/\d{4})?)\s+)?(\d{2}:\d{2}:\d{2})(?:\.\d+)?\s+([a-z0-9!_,-]+)\s+(\S.*?)\s*$`)
	clockTime = regexp.MustCompile(`(?m)^\s*time:\s*(\d{2}:\d{2}:\d{2})`)
	clockDate = regexp.MustCompile(`(?mi)^\s*date:\s*(\d{4}-\d{2}-\d{2}|[a-z]{3}/\d{2}/\d{4})`)
	clockZone = regexp.MustCompile(`(?m)^\s*gmt-offset:\s*([+-]\d{2}:\d{2})`)
)

// deviceClock reads /system clock print. Without it, the clock of the server is used.
func deviceClock(text string, now time.Time) time.Time {
	hour, date, zone := clockTime.FindStringSubmatch(text), clockDate.FindStringSubmatch(text), clockZone.FindStringSubmatch(text)
	if hour == nil || date == nil || zone == nil {
		return now
	}
	layout := "2006-01-02"
	if strings.Contains(date[1], "/") {
		layout = "Jan/02/2006"
	}
	t, err := time.Parse(layout+" 15:04:05 -07:00", date[1]+" "+hour[1]+" "+zone[1])
	if err != nil {
		return now
	}
	return t
}

// parseLog understands the date formats of RouterOS 6 and 7. A line of today has only the
// time, so the clock of the device, read right after the log, gives the day.
func parseLog(text string, clock time.Time) []entry {
	var out []entry
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		m := logLine.FindStringSubmatch(line)
		if m != nil {
			if at, ok := logTime(m[1], m[2], clock); ok {
				out = append(out, entry{at: at, topics: strings.ToLower(m[3]), message: m[4]})
				continue
			}
		}
		if rest := strings.TrimSpace(line); rest != "" && len(out) > 0 {
			last := &out[len(out)-1]
			last.message, last.wrapped = last.message+" "+rest, true
		}
	}
	return out
}

func logTime(date, hour string, clock time.Time) (time.Time, bool) {
	const slack = 5 * time.Minute
	years, days := 0, 0
	layout := "2006-01-02"
	switch {
	case date == "":
		date, days = clock.Format(layout), -1
	case len(date) == len("01-02"):
		date, years = clock.Format("2006-")+date, -1
	case len(date) == len("Jan/02"):
		date, layout, years = date+clock.Format("/2006"), "Jan/02/2006", -1
	case strings.Contains(date, "/"):
		layout = "Jan/02/2006"
	}
	t, err := time.ParseInLocation(layout+" 15:04:05", date+" "+hour, clock.Location())
	if err != nil {
		return t, false
	}
	if t.After(clock.Add(slack)) {
		t = t.AddDate(years, 0, days) // written before midnight, or before the new year
	}
	return t, true
}
