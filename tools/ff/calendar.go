package main

import (
	"errors"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// calendarResult buckets the month's matching sessions by local date so the
// calendar can show every date's agents without a scan per click. Non-Cindy
// sessions bucket by their creation date, as the date lookup does, because
// their export keeps the full session and only accepts a day it started in.
// Cindy buckets by the dates its messages carry.
type calendarResult struct {
	Month   string                  `json:"month"`
	Days    map[string][]sessionRow `json:"days"`
	Skipped int                     `json:"skipped"`
}

func parseMonth(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{"2006-01", "200601"} {
		if day, err := time.ParseInLocation(layout, value, time.Local); err == nil && day.Year() > 0 {
			return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.Local), nil
		}
	}
	return time.Time{}, errors.New("请输入有效月份（YYYY-MM）")
}

func listCalendar(month string) (calendarResult, error) {
	result := calendarResult{Days: map[string][]sessionRow{}}
	first, err := parseMonth(month)
	if err != nil {
		return result, err
	}
	end := first.AddDate(0, 1, 0)
	result.Month = first.Format("2006-01")
	names := loadTopicNames()
	all := localSessions("all")
	type scanResult struct {
		latest map[string]time.Time
		err    error
	}
	scanned := scanSessions(all, func(s sessions.Session) (result scanResult) {
		if rowAgent(s) != "cindy" || !overlapsDates(s, dateRange{start: first, end: end}) {
			return result
		}
		result.latest = map[string]time.Time{}
		result.err = scanDialogue(s, func(at time.Time, _ int) {
			if !at.Before(first) && at.Before(end) {
				day := at.Local().Format(time.DateOnly)
				if at.After(result.latest[day]) {
					result.latest[day] = at
				}
			}
		})
		return result
	})
	var entries []sessionRow
	var entryDays []string
	for i, s := range all {
		if rowAgent(s.Session) != "cindy" {
			if s.Start.Before(first) || !s.Start.Before(end) {
				continue
			}
			day := s.Start.Local().Format(time.DateOnly)
			entries = append(entries, row(s, names))
			entryDays = append(entryDays, day)
			continue
		}
		// Earlier rows can teach the topic names of a later match.
		entry := row(s, names)
		if scanned[i].err != nil {
			result.Skipped++
			continue
		}
		for day, at := range scanned[i].latest {
			matched := entry
			matched.RangeLast = at.Local().Format(time.RFC3339)
			entries = append(entries, matched)
			entryDays = append(entryDays, day)
		}
	}
	fillOpenCodeTurns(entries)
	for i, entry := range entries {
		day := entryDays[i]
		result.Days[day] = append(result.Days[day], entry)
	}
	return result, nil
}
