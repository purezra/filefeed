package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/sessions"
)

var serving bool

type rpcRequest struct {
	ID   int64    `json:"id"`
	Args []string `json:"args"`
}

type rpcResponse struct {
	ID    int64           `json:"id"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

// Short-TTL snapshot cache for localSessions("all") inside the persistent worker
// so quick-index, list, pricing-state, and heatmap triggered in rapid succession
// share a single filesystem discovery pass.
var sessionSnap struct {
	mu     sync.Mutex
	at     time.Time
	rows   []sessions.Managed
	ttl    time.Duration
}

const sessionSnapTTL = 2 * time.Second

func cachedLocalSessions(agent string, force bool) []sessions.Managed {
	if !serving || agent != "all" {
		return localSessions(agent)
	}
	sessionSnap.mu.Lock()
	if !force && sessionSnap.rows != nil && time.Since(sessionSnap.at) < sessionSnapTTL {
		rows := sessionSnap.rows
		sessionSnap.mu.Unlock()
		return rows
	}
	sessionSnap.mu.Unlock()

	rows := localSessions("all")
	sessionSnap.mu.Lock()
	sessionSnap.rows = rows
	sessionSnap.at = time.Now()
	sessionSnap.mu.Unlock()
	return rows
}

func invalidateSessionSnap() {
	sessionSnap.mu.Lock()
	sessionSnap.rows = nil
	sessionSnap.at = time.Time{}
	sessionSnap.mu.Unlock()
}

func runServe() error {
	serving = true
	if err := openEngine(); err != nil {
		return err
	}
	defer func() {
		flushSessionMemo()
		sessions.Saved()
		closeCindyPool()
	}()

	// Pre-seed bundled catalog and refresh stale remote catalog/fx quietly in background.
	go func() {
		ensureCatalogSeeded()
		if catalog.Stale() {
			_ = syncPricingCatalog(context.Background())
		} else {
			_ = fx.Soon()
		}
	}()

	var flushMu sync.Mutex
	var flushTimer *time.Timer
	scheduleFlush := func() {
		flushMu.Lock()
		defer flushMu.Unlock()
		if flushTimer != nil {
			flushTimer.Stop()
		}
		flushTimer = time.AfterFunc(1500*time.Millisecond, func() {
			flushSessionMemo()
			sessions.Saved()
		})
	}

	var writeMu sync.Mutex
	encoder := json.NewEncoder(os.Stdout)
	send := func(resp rpcResponse) {
		writeMu.Lock()
		_ = encoder.Encode(resp)
		writeMu.Unlock()
	}

	// Serialize commands that touch shared listing state, while keeping pure
	// transcript reads / catalog searches snappy.
	var execMu sync.Mutex

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			send(rpcResponse{Error: "invalid request: " + err.Error()})
			continue
		}
		execMu.Lock()
		val, err := dispatchDesktop(req.Args, true)
		execMu.Unlock()
		scheduleFlush()
		if err != nil {
			send(rpcResponse{ID: req.ID, Error: err.Error()})
			continue
		}
		if val == nil {
			send(rpcResponse{ID: req.ID})
			continue
		}
		raw, merr := json.Marshal(val)
		if merr != nil {
			send(rpcResponse{ID: req.ID, Error: merr.Error()})
			continue
		}
		send(rpcResponse{ID: req.ID, Data: raw})
	}
	return scanner.Err()
}

// dispatchDesktop handles both one-shot CLI desktop commands and persistent
// worker RPC calls, returning the Go value to JSON-encode.
func dispatchDesktop(args []string, inWorker bool) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("缺少会话操作")
	}
	switch {
	case args[0] == "archive" && len(args) == 3:
		return saveDay(args[1], args[2], "")
	case args[0] == "install-cli" && len(args) == 1:
		return installCLI()
	case args[0] == "clean-zip" && (len(args) == 6 || len(args) == 7):
		layout := ""
		if len(args) == 7 {
			layout = args[6]
		}
		return exportScope(args[1], args[2], args[3], args[4], args[5], layout)
	case args[0] == "quick-index" && len(args) == 1:
		return collectQuickIndex(cachedLocalSessions("all", false), ""), nil
	case args[0] == "quick-index" && len(args) == 2 && args[1] == "project":
		return projectQuickIndex(cachedLocalSessions("all", false)), nil
	case (args[0] == "list" || args[0] == "list-fresh") && len(args) == 1:
		all := cachedLocalSessions("all", args[0] == "list-fresh")
		cfg := loadPricingConfig()
		rows := make([]sessionRow, 0, len(all))
		names := loadTopicNames()
		for _, s := range all {
			rows = append(rows, rowWithPricing(s, names, cfg))
		}
		fillOpenCodeTurns(rows)
		savePreviewSources(all)
		return rows, nil
	case args[0] == "pricing-state" && len(args) == 1:
		all := cachedLocalSessions("all", false)
		return buildPricingState(all), nil
	case args[0] == "pricing-save" && len(args) == 2:
		var cfg PricingConfig
		if err := json.Unmarshal([]byte(args[1]), &cfg); err != nil {
			return nil, err
		}
		saved, err := savePricingConfig(cfg)
		if err != nil {
			return nil, err
		}
		_ = saved
		return buildPricingState(cachedLocalSessions("all", false)), nil
	case args[0] == "pricing-sync" && len(args) == 1:
		if err := syncPricingCatalog(context.Background()); err != nil {
			return nil, err
		}
		return buildPricingState(cachedLocalSessions("all", false)), nil
	case args[0] == "pricing-search" && (len(args) == 1 || len(args) == 2):
		q := ""
		if len(args) == 2 {
			q = args[1]
		}
		return searchCatalogModels(q, 80), nil
	case args[0] == "list-range" && len(args) == 4:
		if !agentID.MatchString(args[1]) {
			return nil, errors.New("请选择一个 Agent")
		}
		dates, err := parseDateRange(args[2], args[3])
		if err != nil {
			return nil, err
		}
		if !dates.active() {
			return nil, errors.New("请选择开始日期或结束日期")
		}
		return listDateMatches(args[1], dates), nil
	case args[0] == "heatmap" && len(args) == 3:
		return buildHeatmap(args[1], args[2])
	case args[0] == "calendar" && len(args) == 2:
		return listCalendar(args[1])
	case args[0] == "batch" && len(args) == 2:
		return exportBatch(args[1])
	case args[0] == "read" && len(args) == 6:
		dates, err := parseDateRange(args[3], args[4])
		if err != nil {
			return nil, err
		}
		before, err := strconv.Atoi(args[5])
		if err != nil || before < 0 {
			return nil, errors.New("无效的预览位置")
		}
		if s, ok := previewSourceFor(args[1]); ok {
			preview, err := readPreview(s, args[2] == "clean", dates, before)
			if err == nil && len(preview.Parts) > 0 {
				return preview, nil
			}
		}
		s, ok := findBatchSession(args[1])
		if !ok {
			return nil, errors.New("找不到该会话，请刷新列表")
		}
		return readPreview(s, args[2] == "clean", dates, before)
	case (args[0] == "export" || args[0] == "export-clean") && (len(args) == 3 || len(args) == 5):
		s, ok := findBatchSession(args[1])
		if !ok {
			return nil, errors.New("找不到该会话，请刷新列表")
		}
		var dates dateRange
		if len(args) == 5 {
			var err error
			dates, err = parseDateRange(args[3], args[4])
			if err != nil {
				return nil, err
			}
		}
		return nil, exportMarkdown(s, args[2], args[0] == "export-clean", dates)
	default:
		_ = inWorker
		return nil, errors.New("无效的会话操作")
	}
}
