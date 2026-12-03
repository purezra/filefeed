package main

import (
	"runtime"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

type dialogueEvent struct {
	At    time.Time
	Chars int
}

type projectDialogue struct {
	Created, Updated time.Time
	Chars            int
}

func (p *projectDialogue) merge(other projectDialogue) {
	p.Chars += other.Chars
	if !other.Created.IsZero() && (p.Created.IsZero() || other.Created.Before(p.Created)) {
		p.Created = other.Created
	}
	if other.Updated.After(p.Updated) {
		p.Updated = other.Updated
	}
}

func scanProjectDialogue(s sessions.Session) projectDialogue {
	read := func() (projectDialogue, error) {
		var stat projectDialogue
		var answer time.Time
		each := func(at time.Time, part sessions.Part) bool {
			if part.Kind == "answer_complete" {
				if !answer.IsZero() && at.After(answer) {
					stat.merge(projectDialogue{Updated: at})
					answer = time.Time{}
				}
				return true
			}
			chars := dialogueChars(part)
			if chars == 0 {
				return true
			}
			if part.Role == "user" {
				answer = time.Time{}
				stat.merge(projectDialogue{Created: at, Chars: chars})
			} else {
				answer = at
				stat.merge(projectDialogue{Updated: at, Chars: chars})
			}
			return true
		}
		if isCindyStore(s) {
			err := cindyStoreParts(s, each)
			return stat, err
		}
		err := sessions.FileFeedProjectDialogue(s, each)
		return stat, err
	}
	if isCindyStore(s) || s.Agent == "opencode" || s.Agent == "hermes" || s.Agent == "agy" {
		stat, _ := read()
		return stat
	}
	stat, _ := readSessionMemo("project-dialogue:"+s.Agent+":"+s.Start.UTC().Format(time.RFC3339Nano), s.Path, read)
	return stat
}

func scanDialogue(s sessions.Session, each func(time.Time, int)) error {
	emit := func(at time.Time, part sessions.Part) bool {
		if chars := dialogueChars(part); chars > 0 {
			each(at, chars)
		}
		return true
	}
	switch s.Agent {
	case "cindy", "pi", "omp", "raft", "codex", "claude", "qoder", "qoder-cn", "grok":
		if isCindyStore(s) {
			return cindyStoreParts(s, emit)
		}
		events, err := readSessionMemo("dialogue:"+s.Agent+":"+s.Start.UTC().Format(time.RFC3339Nano), s.Path, func() ([]dialogueEvent, error) {
			var events []dialogueEvent
			err := sessions.FileFeedDialogue(s, func(at time.Time, part sessions.Part) bool {
				if chars := dialogueChars(part); chars > 0 {
					events = append(events, dialogueEvent{at, chars})
				}
				return true
			})
			return events, err
		})
		for _, event := range events {
			each(event.At, event.Chars)
		}
		return err
	default:
		return sessions.FileFeedDialogue(s, emit)
	}
}

// Concurrent reads can finish out of order; metadata and topic names are
// assembled by the caller in listing order.
func scanSessions[T any](all []sessions.Managed, scan func(sessions.Session) T) []T {
	results := make([]T, len(all))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(len(all), runtime.GOMAXPROCS(0), 6) {
		workers.Go(func() {
			for i := range jobs {
				results[i] = scan(all[i].Session)
			}
		})
	}
	for i := range all {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	return results
}
