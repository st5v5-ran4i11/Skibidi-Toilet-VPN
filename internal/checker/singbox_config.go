package checker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/st5v5-ran4i11/Skibidi_toilet_VPN/internal/model" // ПОДКЛЮЧЕНО
)

// ============================================================================
// ГЕНЕРАЦИЯ ПОЛНОЙ КОНФИГУРАЦИИ SING-BOX
// ============================================================================

// MarshalSingBoxConfig собирает полноценный конфиг sing-box:
//
//   - mixed inbound на localhost
//   - proxy outbound из NodeInfo
//   - direct outbound
//   - весь трафик через proxy
//
// ИСПРАВЛЕНО: Тип аргумента изменен на model.NodeInfo
func MarshalSingBoxConfig(node model.NodeInfo, port int) ([]byte, error) {
	if node.Protocol == "" {
		return nil, fmt.Errorf("empty node protocol")
	}

	if node.Host == "" {
		return nil, fmt.Errorf("empty node host")
	}

	if node.Port == "" {
		return nil, fmt.Errorf("empty node port")
	}

	serverPort, err := strconv.Atoi(node.Port)
	if err != nil || serverPort <= 0 || serverPort > 65535 {
		return nil, fmt.Errorf("invalid node port: %q", node.Port)
	}

	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid local proxy port: %d", port)
	}

	// Используем твою существующую полноценную систему builders:
	// ИСПРАВЛЕНО: Функция BuildSingBoxOutbound в файле node_parser.go
	// также должна принимать тип model.NodeInfo
	proxyOutbound, err := BuildSingBoxOutbound(node, "proxy")
	if err != nil {
		return nil, fmt.Errorf("build sing-box outbound: %w", err)
	}

	directOutbound := map[string]any{
		"type": "direct",
		"tag":  "direct",
	}

	mixedInbound := map[string]any{
		"type":        "mixed",
		"tag":         "mixed-in",
		"listen":      "127.0.0.1",
		"listen_port": port,
	}

	config := map[string]any{
		"log": map[string]any{
			"level":     "error",
			"timestamp": false,
		},

		"inbounds": []any{
			mixedInbound,
		},

		"outbounds": []any{
			proxyOutbound,
			directOutbound,
		},

		"route": map[string]any{
			"final":                 "proxy",
			"auto_detect_interface": true,
		},
	}

	jsonData, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("marshal sing-box config: %w", err)
	}

	return jsonData, nil
}

// ============================================================================
// СЕТЕВЫЕ УТИЛИТЫ
// ============================================================================

// freePort находит свободный TCP-порт для локального mixed inbound.
func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("listen free port: %w", err)
	}
	defer listener.Close()

	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("failed to get TCP address")
	}

	return addr.Port, nil
}

// waitProxy ждёт появления TCP listener локального mixed inbound.
func waitProxy(
	ctx context.Context,
	port int,
	timeout time.Duration,
) bool {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	address := fmt.Sprintf("127.0.0.1:%d", port)

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false

		case <-deadline.C:
			return false

		default:
			conn, err := net.DialTimeout(
				"tcp",
				address,
				200*time.Millisecond,
			)

			if err == nil {
				_ = conn.Close()
				return true
			}

			select {
			case <-ctx.Done():
				return false

			case <-deadline.C:
				return false

			case <-ticker.C:
			}
		}
	}
}

// newProxyClient создаёт HTTP-клиент, работающий через локальный mixed inbound.
func newProxyClient(
	proxyURL string,
	timeout time.Duration,
) *http.Client {
	proxy, err := url.Parse(proxyURL)
	if err != nil {
		return &http.Client{
			Timeout: timeout,
		}
	}

	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	transport := &http.Transport{
		Proxy:                 http.ProxyURL(proxy),
		ForceAttemptHTTP2:     false,
		DisableKeepAlives:     true,
		MaxIdleConns:          0,
		MaxIdleConnsPerHost:   0,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,

		DialContext: (&net.Dialer{
			Timeout:   timeout,
			KeepAlive: -1,
		}).DialContext,
	}

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,

		CheckRedirect: func(
			req *http.Request,
			via []*http.Request,
		) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}

			return nil
		},
	}
}

// checkService выполняет проверку сервиса через локальный proxy.
func checkService(
	ctx context.Context,
	client *http.Client,
	target string,
) (bool, time.Duration) {
	start := time.Now()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		target,
		nil,
	)
	if err != nil {
		return false, 0
	}

	req.Header.Set(
		"User-Agent",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36",
	)

	req.Header.Set(
		"Range",
		"bytes=0-0",
	)

	resp, err := client.Do(req)
	if err != nil {
		return false, time.Since(start)
	}
	defer resp.Body.Close()

	_, _ = io.CopyN(io.Discard, resp.Body, 1024)

	latency := time.Since(start)

	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return true, latency
	}

	return false, latency
}
