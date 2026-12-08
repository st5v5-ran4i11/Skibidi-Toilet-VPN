package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/checker"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/config"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/core/collector"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/core/control"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/core/events"
	coreprocessor "github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/core/processor"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/fetcher"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/logger"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/model"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/processor"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/progress"
	"go.uber.org/zap"
)

type Status string

const (
	StatusIdle      Status = "IDLE"
	StatusRunning   Status = "RUNNING"
	StatusPausing   Status = "PAUSING"
	StatusPaused    Status = "PAUSED"
	StatusResuming  Status = "RESUMING"
	StatusCompleted Status = "COMPLETED"
	StatusError     Status = "ERROR"
)

type Controller interface {
	Start(context.Context) error
	Stop()
	Pause()
	Resume()
	Status() string
	Progress() *progress.Manager
	Events() *events.Bus
}

type Engine struct {
	cfg     *config.Config
	root    string
	pm      *progress.Manager
	bus     *events.Bus
	gate    *control.PauseGate
	mu      sync.RWMutex
	status  Status
	cancel  context.CancelFunc
	running bool
}

func New(cfg *config.Config, root string) *Engine {
	return &Engine{cfg: cfg, root: root, pm: progress.NewManager(), bus: events.NewBus(), gate: control.NewPauseGate(), status: StatusIdle}
}
func (e *Engine) ValidateRuntime() error {
	if e.cfg == nil {
		return errors.New("nil config")
	}
	binary := filepath.Join(e.root, "tools", "sing-box-lx", "sing-box.exe")
	if _, err := os.Stat(binary); err != nil {
		legacy := filepath.Join(e.root, "tools", "sing-box", "sing-box.exe")
		if _, err2 := os.Stat(legacy); err2 != nil {
			return fmt.Errorf("sing-box-lx/sing-box not found: %w", err)
		}
	}
	return nil
}
func (e *Engine) Progress() *progress.Manager { return e.pm }
func (e *Engine) Events() *events.Bus         { return e.bus }
func (e *Engine) Status() string              { e.mu.RLock(); defer e.mu.RUnlock(); return string(e.status) }
func (e *Engine) Start(parent context.Context) error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return errors.New("engine is already running")
	}
	ctx, cancel := context.WithCancel(parent)
	e.cancel = cancel
	e.running = true
	e.status = StatusRunning
	e.gate.Resume()
	e.mu.Unlock()
	e.bus.Publish(events.Event{Type: events.Start})
	go e.run(ctx)
	return nil
}
func (e *Engine) Stop() {
	e.mu.Lock()
	c := e.cancel
	e.mu.Unlock()
	if c != nil {
		c()
	}
}
func (e *Engine) Pause() {
	e.mu.Lock()
	if !e.running {
		e.mu.Unlock()
		return
	}
	e.status = StatusPausing
	e.mu.Unlock()
	e.gate.Pause()
	e.pm.PauseAll()
	e.mu.Lock()
	e.status = StatusPaused
	e.mu.Unlock()
	e.bus.Publish(events.Event{Type: events.Pause})
}
func (e *Engine) Resume() {
	e.mu.Lock()
	if !e.running {
		e.mu.Unlock()
		return
	}
	e.status = StatusResuming
	e.mu.Unlock()
	e.gate.Resume()
	e.pm.ResumeAll()
	e.mu.Lock()
	e.status = StatusRunning
	e.mu.Unlock()
	e.bus.Publish(events.Event{Type: events.Resume})
}
func (e *Engine) finish(status Status) {
	e.mu.Lock()
	e.running = false
	e.cancel = nil
	e.status = status
	e.mu.Unlock()
	e.bus.Publish(events.Event{Type: events.Complete})
}
func (e *Engine) run(ctx context.Context) {
	err := e.pipeline(ctx)
	if err != nil && ctx.Err() == nil {
		if logger.Log != nil {
			logger.Log.Error("pipeline failed", zap.Error(err))
		}
		e.bus.Publish(events.Event{Type: events.Error, Message: err.Error()})
		e.finish(StatusError)
		return
	}
	if ctx.Err() != nil {
		e.finish(StatusIdle)
		return
	}
	e.finish(StatusCompleted)
}
func (e *Engine) pipeline(ctx context.Context) error {
	mode := normalizeMode(e.cfg.NetworkMode)
	profile := e.cfg.GetActiveProfile()
	services := make(map[string]string, len(profile.EnabledServices))
	for _, name := range profile.EnabledServices {
		if u, ok := e.cfg.AllServices[name]; ok {
			services[name] = u
		}
	}
	if len(services) == 0 {
		return errors.New("no active services configured")
	}
	e.pm.AddStage("FETCHER", progress.UnknownTotal, profile.FetcherWorkers)
	e.pm.AddStage("COLLECTOR", progress.UnknownTotal, 1)
	e.pm.AddStage("PROCESSOR", progress.UnknownTotal, 1)
	e.pm.AddStage("PARSER", progress.UnknownTotal, profile.ParseWorkers)
	e.pm.AddStage("TCP CHECK", progress.UnknownTotal, profile.TCPWorkers)
	e.pm.AddStage("DEEP CHECK", progress.UnknownTotal, e.cfg.GetDeepWorkersCount())
	e.pm.Link("FETCHER", "PARSER")
	e.pm.Link("PARSER", "TCP CHECK")
	e.pm.Link("TCP CHECK", "DEEP CHECK")
	sources, err := config.LoadSources(filepath.Join(e.root, "configs", "sources.yaml"))
	if err != nil {
		return err
	}
	dedup := processor.NewConcurrentDedup()
	f := fetcher.New(e.cfg, sources, e.pm, e.gate)
	raw := f.StreamFetch(ctx, dedup)
	collected := collector.Stream(ctx, raw, e.pm)
	processed := coreprocessor.Stream(ctx, collected, e.pm)
	parsed := checker.StreamParseNodes(ctx, processed, profile.ParseWorkers, e.pm, e.gate)
	tcp := checker.StreamTCPCheck(ctx, parsed, time.Duration(profile.TCPTimeoutMs)*time.Millisecond, profile.TCPWorkers, e.pm, e.gate)
	existing := make(chan model.NodeInfo, 1024)
	existingNodes, err := loadExistingPool(filepath.Join(e.root, "output", "subscriptions", "all_"+mode+".txt"))
	if err != nil {
		return err
	}
	go func() {
		defer close(existing)
		for _, n := range existingNodes {
			if err := e.gate.Wait(ctx); err != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case existing <- n:
			}
		}
	}()
	candidates := mergeNodeStreams(ctx, existing, tcp)
	// Deep total becomes known only after both streams complete; keep unknown while streaming.
	deep := checker.NewDeepChecker(e.singboxPath(), filepath.Join(e.root, "data", "cache"), e.cfg.GetDeepWorkersCount(), time.Duration(profile.DeepTimeoutSec)*time.Second, services)
	results := deep.StreamDeepCheck(ctx, candidates, e.pm, e.gate)
	if err := checker.PipelineConsumer(ctx, results, filepath.Join(e.root, "output", "subscriptions"), mode, profile.MaxOutputLimit, profile.StableOutputLimit, filepath.Join(e.root, "data", "history"), e.pm); err != nil {
		return err
	}
	if e.cfg.RunShareServer {
		return e.startShareServer()
	}
	return nil
}
func (e *Engine) singboxPath() string {
	p := filepath.Join(e.root, "tools", "sing-box-lx", "sing-box.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return filepath.Join(e.root, "tools", "sing-box", "sing-box.exe")
}
func (e *Engine) startShareServer() error {
	cmdArgs := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", filepath.Join(e.root, "cmd", "vpn-manager", "share_server.ps1")}
	cmd := exec.Command("powershell", cmdArgs...)
	cmd.Dir = e.root
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		return err
	}
	return nil
}
func mergeNodeStreams(ctx context.Context, a, b <-chan model.NodeInfo) <-chan model.NodeInfo {
	out := make(chan model.NodeInfo, 2048)
	dedup := processor.NewConcurrentDedup()
	go func() {
		defer close(out)
		for a != nil || b != nil {
			select {
			case <-ctx.Done():
				return
			case n, ok := <-a:
				if !ok {
					a = nil
					continue
				}
				if !dedup.IsUnique(n.Raw) {
					continue
				}
				select {
				case <-ctx.Done():
					return
				case out <- n:
				}
			case n, ok := <-b:
				if !ok {
					b = nil
					continue
				}
				if !dedup.IsUnique(n.Raw) {
					continue
				}
				select {
				case <-ctx.Done():
					return
				case out <- n:
				}
			}
		}
	}()
	return out
}

func loadExistingPool(path string) ([]model.NodeInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []model.NodeInfo
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 32*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		n, err := checker.ParseNode(line)
		if err == nil {
			out = append(out, n)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
func normalizeMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "mobile") {
		return "mobile"
	}
	return "home"
}
