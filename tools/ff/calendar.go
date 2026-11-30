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
	for _, s := range localSessions("all") {
		entry := row(s, names)
		if entry.Agent != "cindy" {
			if s.Start.Before(first) || !s.Start.Before(end) {
				continue
			}
			day := s.Start.Local().Format(time.DateOnly)
			result.Days[day] = append(result.Days[day], entry)
			continue
		}
		latest := map[string]time.Time{}
		err := sessions.FileFeedDatedParts(s.Session, func(at time.Time, part sessions.Part) bool {
			if at.Before(first) || !at.Before(end) || strings.TrimSpace(part.Text) == "" {
				return true
			}
			day := at.Local().Format(time.DateOnly)
			if at.After(latest[day]) {
				latest[day] = at
			}
			return true
		})
		if err != nil {
			result.Skipped++
			continue
		}
		for day, at := range latest {
			matched := entry
			matched.RangeLast = at.Local().Format(time.RFC3339)
			result.Days[day] = append(result.Days[day], matched)
		}
	}
	for _, rows := range result.Days {
		fillOpenCodeTurns(rows)
	}
	return result, nil
}
