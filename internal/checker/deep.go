package checker

import (
	"bytes"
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

	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/core/control"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/logger"
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/model" // ПОДКЛЮЧЕНО
	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/progress"

	"go.uber.org/zap"
)

type DeepChecker struct {
	Binary         string
	WorkDir        string
	Workers        int
	Timeout        time.Duration
	ActiveServices map[string]string
}

func NewDeepChecker(
	binary string,
	workDir string,
	workers int,
	timeout time.Duration,
	services map[string]string,
) *DeepChecker {
	if workers < 1 {
		workers = 1
	}

	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	return &DeepChecker{
		Binary:         binary,
		WorkDir:        workDir,
		Workers:        workers,
		Timeout:        timeout,
		ActiveServices: services,
	}
}

// StreamDeepCheck принимает поток нод и проверяет их параллельно.
// ИСПРАВЛЕНО: Сигнатура метода переведена на типы из пакета model
func (d *DeepChecker) StreamDeepCheck(
	ctx context.Context,
	in <-chan model.NodeInfo,
	pm *progress.Manager, gate ...control.Gate,
) <-chan model.FinalResult {
	var pauseGate control.Gate
	if len(gate) > 0 {
		pauseGate = gate[0]
	}
	workers := d.Workers
	if workers < 1 {
		workers = 1
	}

	out := make(chan model.FinalResult, workers)
	var wg sync.WaitGroup

	if pm != nil {
		pm.SetWorkers("DEEP CHECK", workers)
		pm.StartStage("DEEP CHECK")
	}

	for i := 0; i < workers; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for {
				select {
				case <-ctx.Done():
					return

				case node, ok := <-in:
					if !ok {
						return
					}

					if pauseGate != nil && pauseGate.Wait(ctx) != nil {
						return
					}

					result := d.AdvancedCheck(ctx, node)

					if pm != nil {
						if result.Alive {
							pm.Success("DEEP CHECK")
						} else {
							pm.Fail("DEEP CHECK")
						}
					}

					select {
					case <-ctx.Done():
						return

					case out <- result:
					}
				}
			}
		}()
	}

	go func() {
		wg.Wait()
		if pm != nil {
			pm.Complete("DEEP CHECK")
		}
		close(out)
	}()

	return out
}

// AdvancedCheck запускает отдельный sing-box для одной ноды.
// ИСПРАВЛЕНО: Сигнатура метода переведена на типы из пакета model
func (d *DeepChecker) AdvancedCheck(
	parentCtx context.Context,
	node model.NodeInfo,
) model.FinalResult {
	result := model.FinalResult{
		Node:            node,
		SuccessServices: make(map[string]bool),
	}

	if parentCtx.Err() != nil {
		result.Error = parentCtx.Err()
		return result
	}

	if len(d.ActiveServices) == 0 {
		result.Error = errors.New("no active services configured")
		return result
	}

	port, err := freePort()
	if err != nil {
		result.Error = fmt.Errorf("allocate proxy port: %w", err)
		return result
	}

	// ============================================================
	// Генерация полного sing-box config
	// ============================================================
	configBytes, err := MarshalSingBoxConfig(node, port)
	if err != nil {
		result.Error = err

		if logger.Log != nil {
			logger.Log.Warn(
				"Пропуск невалидной прокси-ноды",
				zap.String("protocol", node.Protocol),
				zap.String("host", node.Host),
				zap.Error(err),
			)
		}

		return result
	}

	// ============================================================
	// Отдельный config файл для конкретной проверки
	// ============================================================
	if err := os.MkdirAll(d.WorkDir, 0755); err != nil {
		result.Error = fmt.Errorf("create sing-box workdir: %w", err)
		return result
	}

	configFile, err := os.CreateTemp(d.WorkDir, "deep-singbox-*.json")
	if err != nil {
		result.Error = fmt.Errorf("create sing-box config: %w", err)
		return result
	}

	configPath := configFile.Name()
	defer func() {
		_ = os.Remove(configPath)
	}()

	if _, err := configFile.Write(configBytes); err != nil {
		_ = configFile.Close()
		result.Error = fmt.Errorf("write sing-box config: %w", err)
		return result
	}

	if err := configFile.Close(); err != nil {
		result.Error = fmt.Errorf("close sing-box config: %w", err)
		return result
	}

	configPath, err = filepath.Abs(configPath)
	if err != nil {
		result.Error = fmt.Errorf("resolve config path: %w", err)
		return result
	}

	// ============================================================
	// Контекст жизни одной проверки
	// ============================================================
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	cmdCtx, cmdCancel := context.WithTimeout(parentCtx, timeout)
	defer cmdCancel()

	// ============================================================
	// Запуск sing-box
	// ============================================================
	cmd := exec.CommandContext(cmdCtx, d.Binary, "run", "-c", configPath)
	cmd.Dir = d.WorkDir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	output := func() string { return stdout.String() + "\n" + stderr.String() }

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	if err := cmd.Start(); err != nil {
		result.Error = fmt.Errorf("start sing-box: %w", err)
		return result
	}

	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// ============================================================
	// Ожидание локального proxy
	// ============================================================
	proxyReady := waitProxy(cmdCtx, port, 4*time.Second)

	if !proxyReady {
		logOutput := strings.TrimSpace(output())

		if cmdCtx.Err() != nil {
			result.Error = fmt.Errorf("sing-box context ended: %w", cmdCtx.Err())
			return result
		}

		if logOutput != "" {
			result.Error = fmt.Errorf("sing-box proxy startup failed: %s", logOutput)
		} else {
			result.Error = errors.New("sing-box proxy startup timeout")
		}

		if logger.Log != nil {
			logger.Log.Debug(
				"sing-box не поднял proxy",
				zap.String("host", node.Host),
				zap.String("protocol", node.Protocol),
				zap.String("config", configPath),
				zap.Error(result.Error),
			)
		}

		return result
	}

	// ============================================================
	// HTTP-клиент через локальный mixed proxy
	// ============================================================
	proxyURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	serviceTimeout := 5 * time.Second

	if remaining := time.Until(time.Now().Add(timeout)); remaining > 0 && remaining < serviceTimeout {
		serviceTimeout = remaining
	}

	client := newProxyClient(proxyURL, serviceTimeout)
	defer client.CloseIdleConnections()

	// ============================================================
	// Проверка сервисов
	// ============================================================
	const runsPerService = 1

	var (
		totalLatency    time.Duration
		successRequests int
		totalRequests   int
		mu              sync.Mutex
		serviceWG       sync.WaitGroup
	)

	localSuccessMap := make(map[string]bool)

	for serviceName, serviceURL := range d.ActiveServices {
		serviceName := serviceName
		serviceURL := serviceURL

		serviceWG.Add(1)
		go func() {
			defer serviceWG.Done()
			var serviceLatency time.Duration

			for i := 0; i < runsPerService; i++ {
				if cmdCtx.Err() != nil {
					return
				}

				ok, latency := checkService(cmdCtx, client, serviceURL)

				mu.Lock()
				totalRequests++
				if ok {
					successRequests++
					serviceLatency += latency
				}
				mu.Unlock()

				if !ok {
					return
				}

				select {
				case <-cmdCtx.Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
			}

			mu.Lock()
			totalLatency += serviceLatency
			localSuccessMap[serviceName] = true
			mu.Unlock()
		}()
	}

	serviceWG.Wait()

	mu.Lock()
	for serviceName, ok := range localSuccessMap {
		if ok {
			result.SuccessServices[serviceName] = true
		}
	}

	if totalRequests > 0 {
		result.SuccessRate = float64(successRequests) / float64(totalRequests)
	}

	if successRequests > 0 {
		result.Alive = true
		result.Latency = totalLatency / time.Duration(successRequests)
		result.StabilityScore = int(result.SuccessRate * 100)

		serviceBonus := len(result.SuccessServices) * 50
		result.Score = CalculateScore(result.Latency) + result.StabilityScore + serviceBonus
	}
	mu.Unlock()

	if result.Alive {
		return result
	}

	logOutput := strings.TrimSpace(output())
	if logOutput != "" {
		result.Error = fmt.Errorf("all services failed; sing-box: %s", logOutput)
	} else if cmdCtx.Err() != nil {
		result.Error = cmdCtx.Err()
	} else {
		result.Error = errors.New("all services failed")
	}

	return result
}
