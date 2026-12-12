package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/egoist/mygo"
)

type AgentModelUsage struct {
	Model        string  `json:"model"`
	Input        int     `json:"input"`
	Output       int     `json:"output"`
	CacheRead    int     `json:"cacheRead"`
	CacheWrite   int     `json:"cacheWrite"`
	CacheWrite1h int     `json:"cacheWrite1h,omitempty"`
	CostUSD      float64 `json:"costUsd"`
	Priced       bool    `json:"priced"`
}

type AgentSession struct {
	Key          string            `json:"key"`
	Agent        string            `json:"agent"`
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	Folder       string            `json:"folder"`
	Path         string            `json:"path"`
	Started      string            `json:"started"`
	Updated      string            `json:"updated"`
	RangeLast    string            `json:"rangeLast,omitempty"`
	Models       []string          `json:"models"`
	ModelUsage   []AgentModelUsage `json:"modelUsage,omitempty"`
	Size         int64             `json:"size"`
	Messages     int               `json:"messages"`
	Prompts      int               `json:"prompts,omitempty"`
	Replies      int               `json:"replies,omitempty"`
	Input        int               `json:"input"`
	Output       int               `json:"output"`
	Cache        int               `json:"cache"`
	CacheRead    int               `json:"cacheRead,omitempty"`
	CacheWrite   int               `json:"cacheWrite,omitempty"`
	CacheWrite1h int               `json:"cacheWrite1h,omitempty"`
	CostUSD      float64           `json:"costUsd,omitempty"`
	Priced       bool              `json:"priced,omitempty"`
	Unpriced     int               `json:"unpriced,omitempty"`
	Readable     bool              `json:"readable"`
	Channel      string            `json:"channel,omitempty"`
	TopicID      string            `json:"topicId,omitempty"`
	Topic        string            `json:"topic,omitempty"`
	Project      string            `json:"project,omitempty"`
	Scheduled    bool              `json:"scheduled,omitempty"`
}

type ModelPriceOverride struct {
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cacheRead"`
	CacheWrite   float64 `json:"cacheWrite"`
	CacheWrite1h float64 `json:"cacheWrite1h,omitempty"`
	Multiplier   float64 `json:"multiplier,omitempty"`
}

type PricingConfig struct {
	Currency         string                        `json:"currency"`
	CustomFxRate     float64                       `json:"customFxRate"`
	GlobalMultiplier float64                       `json:"globalMultiplier"`
	Overrides        map[string]ModelPriceOverride `json:"overrides"`
}

type ResolvedModelPrice struct {
	Model        string  `json:"model"`
	DisplayName  string  `json:"displayName,omitempty"`
	Source       string  `json:"source"`
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cacheRead"`
	CacheWrite   float64 `json:"cacheWrite"`
	CacheWrite1h float64 `json:"cacheWrite1h,omitempty"`
	Multiplier   float64 `json:"multiplier"`
	Priced       bool    `json:"priced"`
}

type CatalogModelEntry struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Provider     string  `json:"provider"`
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cacheRead"`
	CacheWrite   float64 `json:"cacheWrite"`
	CacheWrite1h float64 `json:"cacheWrite1h,omitempty"`
}

type PricingState struct {
	Config           PricingConfig                 `json:"config"`
	CNYPerUSD        float64                       `json:"cnyPerUsd"`
	FxUpdatedAt      string                        `json:"fxUpdatedAt,omitempty"`
	FxStale          bool                          `json:"fxStale"`
	CatalogUpdatedAt string                        `json:"catalogUpdatedAt,omitempty"`
	CatalogCount     int                           `json:"catalogCount"`
	Models           map[string]ResolvedModelPrice `json:"models"`
}

type AgentPart struct {
	Role string `json:"role"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	Text string `json:"text"`
	Cut  int    `json:"cut"`
}

type AgentTranscript struct {
	Parts  []AgentPart `json:"parts"`
	Before int         `json:"before"`
}

type AgentDateRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type AgentDateMatches struct {
	Rows    []AgentSession `json:"rows"`
	Skipped int            `json:"skipped"`
}

// AgentCalendar buckets one month's sessions by local date. Days maps
// YYYY-MM-DD to the sessions that have a conversation on that date.
type AgentCalendar struct {
	Month   string                    `json:"month"`
	Days    map[string][]AgentSession `json:"days"`
	Skipped int                       `json:"skipped"`
}

type AgentArchive struct {
	Path     string `json:"path"`
	Matched  int    `json:"matched"`
	Exported int    `json:"exported"`
}

type AgentExportItem struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

type AgentBatch struct {
	Path     string `json:"path"`
	Matched  int    `json:"matched"`
	Exported int    `json:"exported"`
	Skipped  int    `json:"skipped"`
	Empty    int    `json:"empty"`
}

func (Service) SessionCLI() (string, error) {
	if hasBundledSessionCLI() {
		return cachedPortableSessionCLI()
	}
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return "", err
	}
	for _, p := range []string{
		filepath.Join(dir, "ff.exe"),
		filepath.Join(dir, runtime.GOOS+"-"+runtime.GOARCH, "ff.exe"),
	} {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", errors.New("缺少会话读取组件，请用 npm run build 重新生成 FileFeedGo 便携版")
}

// ---------------------------------------------------------------- Persistent ff.exe Worker

type workerRPCReq struct {
	ID   int64    `json:"id"`
	Args []string `json:"args"`
}

type workerRPCResp struct {
	ID    int64           `json:"id"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

type workerProc struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[int64]chan workerRPCResp
	closed  bool
	closeErr error
}

func startWorkerProc(exe string) (*workerProc, error) {
	cmd := exec.Command(exe, "--filefeed", "serve")
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		return nil, err
	}
	w := &workerProc{
		cmd:     cmd,
		stdin:   stdin,
		pending: map[int64]chan workerRPCResp{},
	}
	go w.readLoop(stdout)
	return w, nil
}

func (w *workerProc) readLoop(stdout io.ReadCloser) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), 64<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var resp workerRPCResp
		if err := json.Unmarshal(line, &resp); err != nil {
			continue
		}
		w.mu.Lock()
		ch, ok := w.pending[resp.ID]
		if ok {
			delete(w.pending, resp.ID)
		}
		w.mu.Unlock()
		if ok {
			ch <- resp
		}
	}
	err := scanner.Err()
	if err == nil {
		err = errors.New("会话服务进程已退出")
	}
	_ = w.cmd.Wait()
	w.mu.Lock()
	w.closed = true
	w.closeErr = err
	for id, ch := range w.pending {
		ch <- workerRPCResp{ID: id, Error: err.Error()}
		delete(w.pending, id)
	}
	w.mu.Unlock()
}

func (w *workerProc) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func (w *workerProc) call(ctx context.Context, id int64, args []string) (workerRPCResp, bool, error) {
	ch := make(chan workerRPCResp, 1)
	w.mu.Lock()
	if w.closed {
		err := w.closeErr
		w.mu.Unlock()
		return workerRPCResp{}, true, err
	}
	w.pending[id] = ch
	w.mu.Unlock()

	payload, err := json.Marshal(workerRPCReq{ID: id, Args: args})
	if err != nil {
		w.mu.Lock()
		delete(w.pending, id)
		w.mu.Unlock()
		return workerRPCResp{}, false, err
	}
	payload = append(payload, '\n')

	w.writeMu.Lock()
	_, werr := w.stdin.Write(payload)
	w.writeMu.Unlock()
	if werr != nil {
		w.mu.Lock()
		delete(w.pending, id)
		w.mu.Unlock()
		return workerRPCResp{}, true, werr
	}

	select {
	case resp := <-ch:
		return resp, false, nil
	case <-ctx.Done():
		w.mu.Lock()
		delete(w.pending, id)
		w.mu.Unlock()
		return workerRPCResp{}, false, fmt.Errorf("会话操作已中止：%w", ctx.Err())
	}
}

func (w *workerProc) stop() {
	w.writeMu.Lock()
	_ = w.stdin.Close()
	w.writeMu.Unlock()
}

var (
	workerMu   sync.Mutex
	workerInst *workerProc
	workerSeq  atomic.Int64
)

func getSessionWorker() (*workerProc, error) {
	workerMu.Lock()
	defer workerMu.Unlock()
	if workerInst != nil && !workerInst.isClosed() {
		return workerInst, nil
	}
	path, err := (Service{}).SessionCLI()
	if err != nil {
		return nil, err
	}
	w, err := startWorkerProc(path)
	if err != nil {
		return nil, err
	}
	workerInst = w
	return w, nil
}

func resetSessionWorker(bad *workerProc) {
	workerMu.Lock()
	if workerInst == bad {
		workerInst = nil
	}
	workerMu.Unlock()
	if bad != nil {
		bad.stop()
	}
}

func warmSessionWorker() {
	_, _ = getSessionWorker()
}

func stopSessionWorker() {
	workerMu.Lock()
	w := workerInst
	workerInst = nil
	workerMu.Unlock()
	if w != nil {
		w.stop()
	}
}

func (s Service) sessionCommand(ctx context.Context, result any, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	for attempt := 0; attempt < 2; attempt++ {
		w, err := getSessionWorker()
		if err != nil {
			return err
		}
		id := workerSeq.Add(1)
		resp, broken, err := w.call(ctx, id, args)
		if err != nil {
			if broken && attempt == 0 {
				resetSessionWorker(w)
				continue
			}
			return err
		}
		if resp.Error != "" {
			if w.isClosed() && attempt == 0 {
				resetSessionWorker(w)
				continue
			}
			return errors.New(resp.Error)
		}
		if result == nil || len(resp.Data) == 0 {
			return nil
		}
		return json.Unmarshal(resp.Data, result)
	}
	return errors.New("无法连接会话读取组件")
}

// ---------------------------------------------------------------- Session & Billing Service Methods

func (s Service) AgentSessions(ctx context.Context) ([]AgentSession, error) {
	var rows []AgentSession
	err := s.sessionCommand(ctx, &rows, "list")
	if err == nil {
		if data, marshalErr := json.Marshal(rows); marshalErr == nil {
			_ = writeRuntimeAsset(agentIndexPath(), data)
		}
	}
	return rows, err
}

func (s Service) AgentSessionsFresh(ctx context.Context) ([]AgentSession, error) {
	var rows []AgentSession
	err := s.sessionCommand(ctx, &rows, "list-fresh")
	if err == nil {
		if data, marshalErr := json.Marshal(rows); marshalErr == nil {
			_ = writeRuntimeAsset(agentIndexPath(), data)
		}
	}
	return rows, err
}

func agentIndexPath() string {
	return filepath.Join(dataDir(), "agent-index-v2.json")
}

func (Service) CachedAgentSessions() []AgentSession {
	var rows []AgentSession
	for _, p := range []string{agentIndexPath(), filepath.Join(dataDir(), "agent-index-v1.json")} {
		if data, err := os.ReadFile(p); err == nil && json.Unmarshal(data, &rows) == nil && len(rows) > 0 {
			return rows
		}
	}
	return rows
}

func quickIndexCachePath(projects bool) string {
	if projects {
		return filepath.Join(dataDir(), "agent-project-index-v1.json")
	}
	return filepath.Join(dataDir(), "agent-quick-index-v1.json")
}

func (Service) CachedAgentQuickIndex(projects bool) AgentQuickIndex {
	var result AgentQuickIndex
	if data, err := os.ReadFile(quickIndexCachePath(projects)); err == nil {
		_ = json.Unmarshal(data, &result)
	}
	return result
}

func pricingStateCachePath() string {
	return filepath.Join(dataDir(), "agent-pricing-state-v1.json")
}

func (Service) CachedPricingState() PricingState {
	var state PricingState
	if data, err := os.ReadFile(pricingStateCachePath()); err == nil {
		_ = json.Unmarshal(data, &state)
	}
	return state
}

func (s Service) PricingState(ctx context.Context) (PricingState, error) {
	var state PricingState
	err := s.sessionCommand(ctx, &state, "pricing-state")
	if err == nil {
		if data, merr := json.Marshal(state); merr == nil {
			_ = writeRuntimeAsset(pricingStateCachePath(), data)
		}
	}
	return state, err
}

func (s Service) SavePricingConfig(ctx context.Context, cfg PricingConfig) (PricingState, error) {
	var state PricingState
	raw, err := json.Marshal(cfg)
	if err != nil {
		return state, err
	}
	err = s.sessionCommand(ctx, &state, "pricing-save", string(raw))
	if err == nil {
		if data, merr := json.Marshal(state); merr == nil {
			_ = writeRuntimeAsset(pricingStateCachePath(), data)
		}
	}
	return state, err
}

func (s Service) SyncModelCatalog(ctx context.Context) (PricingState, error) {
	var state PricingState
	err := s.sessionCommand(ctx, &state, "pricing-sync")
	if err == nil {
		if data, merr := json.Marshal(state); merr == nil {
			_ = writeRuntimeAsset(pricingStateCachePath(), data)
		}
	}
	return state, err
}

func (s Service) SearchCatalogModels(ctx context.Context, query string) ([]CatalogModelEntry, error) {
	var entries []CatalogModelEntry
	err := s.sessionCommand(ctx, &entries, "pricing-search", query)
	return entries, err
}

func (s Service) InstallSessionCLI(ctx context.Context) (string, error) {
	var path string
	err := s.sessionCommand(ctx, &path, "install-cli")
	return path, err
}

type AgentProject struct {
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Updated string `json:"updated"`
	Created string `json:"created,omitempty"`
	Chars   int    `json:"chars"`
}

type AgentQuickIndex struct {
	Agents   map[string]int `json:"agents"`
	Projects []AgentProject `json:"projects"`
}

func (s Service) AgentQuickIndex(ctx context.Context, projects bool) (AgentQuickIndex, error) {
	var result AgentQuickIndex
	args := []string{"quick-index"}
	if projects {
		args = append(args, "project")
	}
	err := s.sessionCommand(ctx, &result, args...)
	if err == nil {
		if data, merr := json.Marshal(result); merr == nil {
			_ = writeRuntimeAsset(quickIndexCachePath(projects), data)
		}
	}
	return result, err
}

func (s Service) ExportCleanZip(ctx context.Context, project, label, agent string, dates AgentDateRange, layout string) (AgentBatch, error) {
	var result AgentBatch
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "导出纯净对话 ZIP",
		DefaultPath: batchExportFilename(label, time.Now(), "zip"),
		Filters:     []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}},
	})
	if err != nil || path == "" {
		return result, err
	}
	err = s.sessionCommand(ctx, &result, "clean-zip", project, agent, dates.From, dates.To, path, layout)
	return result, err
}

func (s Service) AgentDateSessions(ctx context.Context, agent string, dates AgentDateRange) (AgentDateMatches, error) {
	var result AgentDateMatches
	err := s.sessionCommand(ctx, &result, "list-range", agent, dates.From, dates.To)
	return result, err
}

type HeatAgent struct {
	Agent        string            `json:"agent"`
	Chars        int               `json:"chars"`
	Sessions     []string          `json:"sessions"`
	Input        int               `json:"input,omitempty"`
	Output       int               `json:"output,omitempty"`
	CacheRead    int               `json:"cacheRead,omitempty"`
	CacheWrite   int               `json:"cacheWrite,omitempty"`
	CacheWrite1h int               `json:"cacheWrite1h,omitempty"`
	CostUSD      float64           `json:"costUsd,omitempty"`
	Unpriced     int               `json:"unpriced,omitempty"`
	Models       []AgentModelUsage `json:"models,omitempty"`
}

type HeatProject struct {
	Name       string      `json:"name"`
	Folder     string      `json:"folder"`
	Chars      int         `json:"chars"`
	Input      int         `json:"input,omitempty"`
	Output     int         `json:"output,omitempty"`
	CacheRead  int         `json:"cacheRead,omitempty"`
	CacheWrite int         `json:"cacheWrite,omitempty"`
	CostUSD    float64     `json:"costUsd,omitempty"`
	Unpriced   int         `json:"unpriced,omitempty"`
	Agents     []HeatAgent `json:"agents"`
}

type HeatDay struct {
	Chars      int           `json:"chars"`
	Input      int           `json:"input,omitempty"`
	Output     int           `json:"output,omitempty"`
	CacheRead  int           `json:"cacheRead,omitempty"`
	CacheWrite int           `json:"cacheWrite,omitempty"`
	CostUSD    float64       `json:"costUsd,omitempty"`
	Unpriced   int           `json:"unpriced,omitempty"`
	Projects   []HeatProject `json:"projects"`
}

type Heatmap struct {
	From    string             `json:"from"`
	To      string             `json:"to"`
	Days    map[string]HeatDay `json:"days"`
	Agents  []string           `json:"agents"`
	Skipped map[string]int     `json:"skipped"`
}

func (s Service) AgentHeatmap(ctx context.Context, from, to string) (Heatmap, error) {
	var result Heatmap
	err := s.sessionCommand(ctx, &result, "heatmap", from, to)
	return result, err
}

func (s Service) AgentCalendar(ctx context.Context, month string) (AgentCalendar, error) {
	var result AgentCalendar
	err := s.sessionCommand(ctx, &result, "calendar", month)
	return result, err
}

func (s Service) AgentTranscript(ctx context.Context, key string, clean bool, dates AgentDateRange, before int) (AgentTranscript, error) {
	var transcript AgentTranscript
	mode := "full"
	if clean {
		mode = "clean"
	}
	err := s.sessionCommand(ctx, &transcript, "read", key, mode, dates.From, dates.To, strconv.Itoa(before))
	return transcript, err
}

func sessionExportFilename(agent string, exportedAt time.Time, clean bool) string {
	agent = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, agent)
	if agent == "" {
		agent = "agent"
	}
	name := agent + "_" + exportedAt.Format("200601021504") + "_filefeed"
	if clean {
		name += "_clean"
	}
	return name + ".md"
}

func (s Service) ExportAgentSession(ctx context.Context, key, agent string, clean bool, dates AgentDateRange) (string, error) {
	command := "export"
	if clean {
		command = "export-clean"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "导出会话 Markdown",
		DefaultPath: sessionExportFilename(agent, time.Now(), clean),
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := s.sessionCommand(ctx, nil, command, key, path, dates.From, dates.To); err != nil {
		return "", err
	}
	return path, nil
}

func (s Service) ExportAgentSessions(ctx context.Context, group string, items []AgentExportItem, clean bool, format string, dates AgentDateRange) (AgentBatch, error) {
	var result AgentBatch
	if len(items) == 0 {
		return result, errors.New("没有可导出的会话")
	}
	var output string
	switch format {
	case "zip", "markdown":
		extension, title, filter := "zip", "导出会话压缩包", "ZIP"
		if format == "markdown" {
			extension, title, filter = "md", "合并导出会话 Markdown", "Markdown"
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: mygo.CallerWindow(ctx), Title: title,
			DefaultPath: batchExportFilename(group, time.Now(), extension),
			Filters:     []mygo.FileFilter{{Name: filter, Extensions: []string{extension}}},
		})
		if err != nil || path == "" {
			return result, err
		}
		output = path
	default:
		return result, errors.New("无效的会话导出格式")
	}
	manifest, err := json.Marshal(struct {
		AgentDateRange
		Output  string            `json:"output"`
		Zip     bool              `json:"zip"`
		Merge   bool              `json:"merge"`
		Clean   bool              `json:"clean"`
		Name    string            `json:"name"`
		Entries []AgentExportItem `json:"entries"`
	}{dates, output, format == "zip", format == "markdown", clean, group, items})
	if err != nil {
		return result, err
	}
	file, err := os.CreateTemp("", "filefeed-batch-*.json")
	if err != nil {
		return result, err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(manifest); err != nil {
		file.Close()
		return result, err
	}
	if err := file.Close(); err != nil {
		return result, err
	}
	err = s.sessionCommand(ctx, &result, "batch", file.Name())
	return result, err
}

func batchExportFilename(group string, at time.Time, extension string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' {
			return r
		}
		return '-'
	}, group)
	name = strings.Join(strings.Fields(name), " ")
	runes := []rune(strings.Trim(name, " -"))
	if len(runes) > 50 {
		runes = runes[:50]
	}
	name = strings.TrimSpace(string(runes))
	if name == "" {
		name = "filefeed"
	}
	return name + "_" + at.Format("200601021504") + "." + extension
}

func (s Service) SaveAgentArchive(ctx context.Context, agent, date string) (AgentArchive, error) {
	var result AgentArchive
	err := s.sessionCommand(ctx, &result, "archive", agent, date)
	return result, err
}
