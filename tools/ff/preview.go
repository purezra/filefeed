package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/sessions"
)

var previewMem struct {
	mu      sync.RWMutex
	sources map[string]previewSource
}

const previewSize = 100
const previewPartSize = 8000

type sessionPreview struct {
	Parts  []sessions.Part `json:"parts"`
	Before int             `json:"before"`
}

type previewSource struct {
	Path     string    `json:"path"`
	BranchOf string    `json:"branchOf,omitempty"`
	Start    time.Time `json:"start"`
}

func previewSourcesPath() string {
	root, err := appData()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "agent-preview-sources-v1.json")
}

func savePreviewSources(all []sessions.Managed) {
	sources := make(map[string]previewSource, len(all))
	for _, row := range all {
		if row.Transcript && row.Path != "" {
			sources[sessions.SessionRef(row.Session)] = previewSource{row.Path, row.BranchOf, row.Start}
		}
	}
	previewMem.mu.Lock()
	previewMem.sources = sources
	previewMem.mu.Unlock()
	if serving {
		return
	}
	path := previewSourcesPath()
	if path == "" {
		return
	}
	_ = writeAtomic(path, func(w io.Writer) error { return json.NewEncoder(w).Encode(sources) })
}

func previewSourceFor(key string) (sessions.Session, bool) {
	agent, id, ok := strings.Cut(key, ":")
	if !ok {
		return sessions.Session{}, false
	}
	previewMem.mu.RLock()
	if previewMem.sources != nil {
		source, found := previewMem.sources[key]
		previewMem.mu.RUnlock()
		if found {
			return sessions.Session{Agent: agent, ID: id, Path: source.Path, BranchOf: source.BranchOf, Start: source.Start}, true
		}
	} else {
		previewMem.mu.RUnlock()
	}
	data, err := os.ReadFile(previewSourcesPath())
	if err != nil {
		return sessions.Session{}, false
	}
	var sources map[string]previewSource
	if json.Unmarshal(data, &sources) != nil {
		return sessions.Session{}, false
	}
	previewMem.mu.Lock()
	previewMem.sources = sources
	previewMem.mu.Unlock()
	source, ok := sources[key]
	return sessions.Session{Agent: agent, ID: id, Path: source.Path, BranchOf: source.BranchOf, Start: source.Start}, ok
}

func readPreview(s sessions.Session, clean bool, dates dateRange, before int) (sessionPreview, error) {
	var ring [previewSize]sessions.Part
	total := 0
	each := func(part sessions.Part) bool {
		if clean && ((part.Role != "user" && part.Role != "assistant") || (part.Kind != "text" && part.Kind != "image")) {
			return true
		}
		part.Text = strings.TrimSpace(part.Text)
		if part.Text == "" {
			return true
		}
		if before > 0 && total == before {
			return false
		}
		if len(part.Text) > previewPartSize {
			runes := 0
			for offset := range part.Text {
				if runes == previewPartSize {
					part.Cut += utf8.RuneCountInString(part.Text[offset:])
					part.Text = strings.Clone(part.Text[:offset])
					break
				}
				runes++
			}
		}
		ring[total%previewSize] = part
		total++
		return true
	}
	var err error
	if dates.active() && s.Agent == "cindy" {
		err = dates.parts(s, func(_ time.Time, part sessions.Part) bool { return each(part) })
	} else {
		err = sessionParts(s, each)
	}
	start := max(0, total-previewSize)
	out := sessionPreview{Parts: make([]sessions.Part, 0, total-start), Before: start}
	for i := start; i < total; i++ {
		out.Parts = append(out.Parts, ring[i%previewSize])
	}
	return out, err
}
