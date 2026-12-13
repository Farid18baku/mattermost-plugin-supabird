package supabird

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	atSuffix = regexp.MustCompile(`(?is)^(.*?)\s+at\s+(\S+(?:\s+\d{2}:\d{2}(?::\d{2})?)?)\s*$`)
	isoLike  = regexp.MustCompile(`(?i)^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?)?(?:Z|[+-]\d{2}:?\d{2})?$`)
	hasZone  = regexp.MustCompile(`(?i)(Z|[+-]\d{2}:?\d{2})$`)
)

// ParseSchedule splits "some text at 2026-12-24T10:00Z" into text and time. A trailing "at <x>" that is not an
// ISO date or time stays in the text. A time without an offset is UTC; a date alone means 09:00 UTC.
func ParseSchedule(args string) (text string, at *time.Time, problem string) {
	text = strings.TrimSpace(args)
	if m := atSuffix.FindStringSubmatch(args); m != nil {
		t := strings.Join(strings.Fields(m[2]), "T")
		if isoLike.MatchString(t) {
			parsed, ok := parseISO(t)
			if !ok {
				return "", nil, fmt.Sprintf("I could not read %q as a date and time. Use for example `at 2026-12-24T10:00Z`.", m[2])
			}
			text = strings.TrimSpace(m[1])
			at = &parsed
		}
	}
	if text == "" {
		return "", nil, "Add the post text: `/supabird schedule <text>`."
	}
	return text, at, ""
}

func parseISO(s string) (time.Time, bool) {
	if len(s) == 10 {
		s += "T09:00:00Z"
	} else if !hasZone.MatchString(s) {
		s += "Z"
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04Z", "2006-01-02T15:04Z07:00", "2006-01-02T15:04-0700", "2006-01-02T15:04:05-0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// FormatWhen shows a time as "2026-12-24 10:00 UTC".
func FormatWhen(s string) string {
	if s == "" {
		return "a time SupaBird chose"
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.UTC().Format("2006-01-02 15:04") + " UTC"
}

// Shorten flattens whitespace and cuts to n characters.
func Shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
