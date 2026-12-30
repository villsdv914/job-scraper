package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	vagueLoc        = regexp.MustCompile(`(?i)^\s*(\d+\s+locations?|multiple locations?|various)\s*$`)
	relativeDaysRe  = regexp.MustCompile(`(?i)posted\s+(\d+)(\+?)\s+days?\s+ago`)
)

// matchTerm matches short alphabetic terms ("go", "ai", "sse") as whole words
// and everything else as a case-insensitive substring.
func matchTerm(text, term string) bool {
	t := strings.ToLower(strings.TrimSpace(term))
	s := strings.ToLower(text)
	if t == "" {
		return false
	}
	if (len(t) <= 3 && isAlpha(t)) || t == "india" {
		for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if w == t {
				return true
			}
		}
		return false
	}
	return strings.Contains(s, t)
}

func isAlpha(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

func anyMatch(text string, terms []string) bool {
	for _, t := range terms {
		if matchTerm(text, t) {
			return true
		}
	}
	return false
}

// Keep reports whether a job passes the filters as of now.
func (f Filters) Keep(j Job) bool {
	return f.KeepAt(j, time.Now())
}

// KeepAt reports whether a job passes the filters as of the given time.
func (f Filters) KeepAt(j Job, now time.Time) bool {
	if f.MaxAgeDays > 0 && !j.Undated {
		fresh, ok := isWithinMaxAge(j.Posted, now, f.MaxAgeDays)
		if !ok {
			if !f.KeepUnknownDate {
				return false
			}
		} else if !fresh {
			return false
		}
	}
	if len(f.TitleInclude) > 0 && !anyMatch(j.Title, f.TitleInclude) {
		return false
	}
	if anyMatch(j.Title, f.TitleExclude) {
		return false
	}
	if len(f.LocationInclude) == 0 {
		return true
	}
	loc := strings.TrimSpace(j.Location)
	if loc == "" || vagueLoc.MatchString(loc) {
		return f.KeepVagueLocation
	}
	if !anyMatch(loc, f.LocationInclude) {
		return false
	}
	if anyMatch(loc, f.LocationExclude) && !anyMatch(loc, f.IndiaTerms) {
		return false
	}
	if anyMatch(loc, f.CityExclude) && !f.namesWantedCity(loc) {
		return false
	}
	return true
}

func (f Filters) namesWantedCity(loc string) bool {
	for _, t := range f.LocationInclude {
		if t != "india" && t != "ind" && matchTerm(loc, t) {
			return true
		}
	}
	return false
}

// isWithinMaxAge checks whether posted is within maxDays*24h of now.
// Full timestamps (RFC3339 / RFC3339Nano / ISO datetime) are compared against
// the exact current time `now`; date-only and relative strings compare by days.
// Returns ok=false when missing or unparseable.
func isWithinMaxAge(posted string, now time.Time, maxDays int) (fresh bool, ok bool) {
	s := strings.Join(strings.Fields(strings.TrimSpace(posted)), " ")
	if s == "" {
		return false, false
	}
	low := strings.ToLower(s)
	if low == "today" || low == "posted today" {
		return true, true
	}
	if low == "yesterday" || low == "posted yesterday" {
		return 1 <= maxDays, true
	}
	if m := relativeDaysRe.FindStringSubmatch(low); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return false, false
		}
		if m[2] == "+" {
			return (n + 1) <= maxDays, true
		}
		return n <= maxDays, true
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return now.Sub(t) <= time.Duration(maxDays)*24*time.Hour, true
		}
	}
	var t time.Time
	var err error
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		t, err = time.Parse("2006-01-02", s[:10])
	} else {
		t, err = time.Parse("January 2, 2006", s)
	}
	if err != nil {
		return false, false
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	days := int(today.Sub(t).Hours() / 24)
	if days < 0 {
		days = 0
	}
	return days <= maxDays, true
}
