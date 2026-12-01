package main

import (
	"errors"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

type dateRange struct {
	start        time.Time
	end          time.Time
	messageTimes bool
}

func parseDateRange(from, to string) (dateRange, error) {
	parse := func(value string) (time.Time, error) {
		if value == "" {
			return time.Time{}, nil
		}
		day, err := time.ParseInLocation(time.DateOnly, value, time.Local)
		if err != nil || day.Year() < 1 {
			return time.Time{}, errors.New("请输入有效日期（YYYY-MM-DD）")
		}
		return day, nil
	}
	start, err := parse(from)
	if err != nil {
		return dateRange{}, err
	}
	end, err := parse(to)
	if err != nil {
		return dateRange{}, err
	}
	if !end.IsZero() {
		if end.Before(start) {
			return dateRange{}, errors.New("结束日期不能早于开始日期")
		}
		end = end.AddDate(0, 0, 1)
	}
	return dateRange{start: start, end: end}, nil
}

func (d dateRange) active() bool { return !d.start.IsZero() || !d.end.IsZero() }

func (d dateRange) includes(at time.Time) bool {
	return !at.IsZero() && !at.Before(d.start) && (d.end.IsZero() || at.Before(d.end))
}

func (d dateRange) parts(s sessions.Session, each func(time.Time, sessions.Part) bool) error {
	return datedSessionParts(s, func(at time.Time, part sessions.Part) bool {
		if !d.includes(at) || strings.TrimSpace(part.Text) == "" {
			return true
		}
		return each(at, part)
	})
}

func exportByMessage(s sessions.Session, dates dateRange) bool {
	return dates.active() && (s.Agent == "cindy" || dates.messageTimes && sessions.FileFeedMessageTimes(s.Agent))
}

func overlapsDates(s sessions.Session, dates dateRange) bool {
	return (s.Last.IsZero() || !s.Last.Before(dates.start)) &&
		(dates.end.IsZero() || s.Start.IsZero() || s.Start.Before(dates.end))
}

var errNoDatedContent = errors.New("该日期范围内没有可导出的内容")

type dateMatches struct {
	Rows    []sessionRow `json:"rows"`
	Skipped int          `json:"skipped"`
}

func listDateMatches(agent string, dates dateRange) dateMatches {
	result := dateMatches{Rows: []sessionRow{}}
	names := loadTopicNames()
	all := localSessions(agent)
	type scanResult struct {
		latest time.Time
		err    error
	}
	scanned := scanSessions(all, func(s sessions.Session) (result scanResult) {
		if rowAgent(s) == "cindy" && overlapsDates(s, dates) {
			result.err = scanDialogue(s, func(at time.Time, _ int) {
				if dates.includes(at) && at.After(result.latest) {
					result.latest = at
				}
			})
		}
		return result
	})
	for i, s := range all {
		if rowAgent(s.Session) != "cindy" {
			if dates.includes(s.Start) {
				result.Rows = append(result.Rows, row(s, names))
			}
			continue
		}
		if scanned[i].err != nil {
			result.Skipped++
			continue
		}
		if latest := scanned[i].latest; !latest.IsZero() {
			matched := row(s, names)
			matched.RangeLast = latest.Local().Format(time.RFC3339)
			result.Rows = append(result.Rows, matched)
		}
	}
	fillOpenCodeTurns(result.Rows)
	return result
}
