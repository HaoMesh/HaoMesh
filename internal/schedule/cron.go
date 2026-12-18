// Package schedule implements the small subset of 5-field cron used by source
// refresh schedules. Evaluation is in UTC to match the scheduler's timestamps.
package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Cron is a parsed 5-field expression: minute hour day-of-month month weekday.
type Cron struct {
	minute, hour, dom, month, dow map[int]bool
	domRestricted, dowRestricted  bool
}

// ParseCron parses a standard 5-field cron expression. Supported syntax:
// *, lists (1,2), ranges (1-5), steps ( */15, 1-30/5 ) and single values.
// Weekday 7 is accepted as Sunday.
func ParseCron(spec string) (*Cron, error) {
	fields := strings.Fields(strings.TrimSpace(spec))
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron must have 5 fields")
	}
	parseField := func(raw string, min, max int) (map[int]bool, error) {
		set := map[int]bool{}
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				return nil, fmt.Errorf("empty cron part")
			}
			step := 1
			if base, stepRaw, ok := strings.Cut(part, "/"); ok {
				parsed, err := strconv.Atoi(stepRaw)
				if err != nil || parsed <= 0 {
					return nil, fmt.Errorf("invalid cron step %q", part)
				}
				step = parsed
				part = base
			}
			lo, hi := min, max
			if part != "*" {
				if a, b, ok := strings.Cut(part, "-"); ok {
					v1, err1 := strconv.Atoi(a)
					v2, err2 := strconv.Atoi(b)
					if err1 != nil || err2 != nil || v1 < min || v2 > max || v1 > v2 {
						return nil, fmt.Errorf("invalid cron range %q", part)
					}
					lo, hi = v1, v2
				} else {
					v, err := strconv.Atoi(part)
					if err != nil || v < min || v > max {
						return nil, fmt.Errorf("invalid cron value %q", part)
					}
					lo, hi = v, v
				}
			}
			for v := lo; v <= hi; v += step {
				set[v] = true
			}
		}
		if len(set) == 0 {
			return nil, fmt.Errorf("empty cron field %q", raw)
		}
		return set, nil
	}
	minute, err := parseField(fields[0], 0, 59)
	if err != nil {
		return nil, err
	}
	hour, err := parseField(fields[1], 0, 23)
	if err != nil {
		return nil, err
	}
	dom, err := parseField(fields[2], 1, 31)
	if err != nil {
		return nil, err
	}
	month, err := parseField(fields[3], 1, 12)
	if err != nil {
		return nil, err
	}
	dow, err := parseField(fields[4], 0, 7)
	if err != nil {
		return nil, err
	}
	if dow[7] {
		dow[0] = true
		delete(dow, 7)
	}
	return &Cron{
		minute: minute, hour: hour, dom: dom, month: month, dow: dow,
		domRestricted: fields[2] != "*",
		dowRestricted: fields[4] != "*",
	}, nil
}

// Valid reports whether spec parses as a cron expression.
func Valid(spec string) bool {
	if strings.TrimSpace(spec) == "" {
		return true
	}
	_, err := ParseCron(spec)
	return err == nil
}

func (c *Cron) matches(t time.Time) bool {
	if !c.minute[t.Minute()] || !c.hour[t.Hour()] || !c.month[int(t.Month())] {
		return false
	}
	domMatch := c.dom[t.Day()]
	dowMatch := c.dow[int(t.Weekday())]
	if c.domRestricted && c.dowRestricted {
		return domMatch || dowMatch
	}
	if c.domRestricted {
		return domMatch
	}
	if c.dowRestricted {
		return dowMatch
	}
	return true
}

// Next returns the first matching minute strictly after the supplied time.
func (c *Cron) Next(after time.Time) time.Time {
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := after.AddDate(5, 0, 0)
	for !t.After(limit) {
		if c.matches(t) {
			return t
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}
}

// NextCron is a convenience wrapper: empty spec returns zero time, invalid
// expressions return an error.
func NextCron(spec string, after time.Time) (time.Time, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return time.Time{}, nil
	}
	c, err := ParseCron(spec)
	if err != nil {
		return time.Time{}, err
	}
	return c.Next(after.UTC()).UTC(), nil
}
