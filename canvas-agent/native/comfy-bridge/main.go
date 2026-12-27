package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

type jsonMap map[string]any

type bridgeOptions struct {
	Server         string   `json:"server"`
	Token          string   `json:"token"`
	Comfy          string   `json:"comfy"`
	WorkflowDir    string   `json:"workflowDir"`
	AllowedOrigins []string `json:"allowedOrigins,omitempty"`
}

func main() {
	options, err := parseOptions(os.Args[1:])
	if err != nil {
		fatal(err)
	}
	store, err := newRecoveryStore(options)
	if err != nil {
		fatal(fmt.Errorf("初始化 Bridge 本机恢复目录失败：%w", err))
	}

	rootCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	var wg sync.WaitGroup
	outputServer, err := startOutputServer(options, store, &wg)
	if err != nil {
		fatal(fmt.Errorf("启动 Bridge 本地结果服务失败：%w", err))
	}

	fmt.Printf("ComfyUI Bridge connecting to %s\n", options.Server)
	fmt.Printf("ComfyUI Bridge outputs available at http://%s\n", bridgeOutputAddress)

	prepareRecovery(store)

	wg.Add(4)
	go func() {
		defer wg.Done()
		heartbeatLoop(rootCtx, options)
	}()
	go func() {
		defer wg.Done()
		inspectLoop(rootCtx, options)
	}()
	go func() {
		defer wg.Done()
		outboxLoop(rootCtx, options, store)
	}()
	go func() {
		defer wg.Done()
		maintenanceLoop(rootCtx, store)
	}()

	resumeDurableJobs(rootCtx, options, store)
	for rootCtx.Err() == nil {
		request, err := pollRequest(rootCtx, options, store, "execute")
		if err != nil {
			if rootCtx.Err() != nil {
				break
			}
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge: %v\n", err)
			if !sleepContext(rootCtx, 2500*time.Millisecond) {
				break
			}
			continue
		}
		if request != nil {
			executeDurableRequest(rootCtx, options, store, *request)
		}
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelShutdown()
	if err := outputServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "ComfyUI Bridge 关闭本地结果服务失败：%v\n", err)
	}
	wg.Wait()
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// parseOptions 解析命令行参数、环境变量与本机配置：
// 优先支持从环境变量 COMFY_BRIDGE_TOKEN 读取令牌，避免 --token 暴露在系统进程列表（ps aux）中。
func parseOptions(args []string) (bridgeOptions, error) {
	return parseOptionsWithEnv(args, os.Getenv)
}

func parseOptionsWithEnv(args []string, getenv func(string) string) (bridgeOptions, error) {
	value := func(name string) string {
		for index, item := range args {
			if item == name && index+1 < len(args) {
				return strings.TrimSpace(args[index+1])
			}
		}
		return ""
	}
	options := bridgeOptions{}
	if persisted, err := loadBridgeOptions(); err != nil {
		return options, err
	} else if persisted != nil {
		options = *persisted
	}
	if raw := value("--server"); raw != "" {
		options.Server = strings.TrimRight(raw, "/")
	}
	// 优先读取环境变量 COMFY_BRIDGE_TOKEN；未设置时再回退命令行 --token。
	if envToken := strings.TrimSpace(getenv("COMFY_BRIDGE_TOKEN")); envToken != "" {
		options.Token = envToken
	} else if raw := value("--token"); raw != "" {
		options.Token = raw
	}
	if raw := value("--comfy"); raw != "" {
		options.Comfy = strings.TrimRight(raw, "/")
	}
	if raw := value("--workflow-dir"); raw != "" {
		options.WorkflowDir = raw
	}
	if raw := strings.TrimSpace(getenv("COMFY_BRIDGE_ALLOWED_ORIGINS")); raw != "" {
		options.AllowedOrigins = parseOriginList(raw)
	}
	if raw := value("--allowed-origins"); raw != "" {
		options.AllowedOrigins = parseOriginList(raw)
	}
	if options.Comfy == "" {
		options.Comfy = "http://127.0.0.1:8188"
	}
	if options.Server == "" || options.Token == "" {
		return options, errors.New("需要 --server 和 COMFY_BRIDGE_TOKEN（或 --token）；首次启动请使用网页生成的启动命令")
	}
	if err := validateHTTPURL(options.Comfy, "--comfy"); err != nil {
		return options, err
	}
	if err := validateHTTPURL(options.Server, "--server"); err != nil {
		return options, err
	}
	for _, origin := range options.AllowedOrigins {
		if err := validateHTTPURL(origin, "--allowed-origins"); err != nil {
			return options, err
		}
	}
	if err := saveBridgeOptions(options); err != nil {
		return options, fmt.Errorf("保存 Bridge 本机配置失败：%w", err)
	}
	return options, nil
}

func parseOriginList(raw string) []string {
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, item := range parts {
		trimmed := strings.TrimRight(strings.TrimSpace(item), "/")
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	return result
}

func bridgeOptionsPath() (string, error) {
	if runtime.GOOS == "windows" {
		base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if base == "" {
			return "", errors.New("LOCALAPPDATA 未设置，无法保存 Bridge 本机配置")
		}
		return filepath.Join(base, "InfiniteCanvas", "comfy-bridge.json"), nil
	}
	base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("无法确定用户配置目录：%w", err)
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "mfncanvas", "comfy-bridge.json"), nil
}

func loadBridgeOptions() (*bridgeOptions, error) {
	path, err := bridgeOptionsPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取 Bridge 本机配置失败：%w", err)
	}
	var options bridgeOptions
	if err := json.Unmarshal(data, &options); err != nil {
		return nil, fmt.Errorf("Bridge 本机配置格式无效：%w", err)
	}
	return &options, nil
}

func saveBridgeOptions(options bridgeOptions) error {
	path, err := bridgeOptionsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(options, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func validateHTTPURL(value, label string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return fmt.Errorf("%s 只支持不含账号密码的完整 HTTP/HTTPS 地址", label)
	}
	return nil
}

func heartbeatLoop(ctx context.Context, options bridgeOptions) {
	heartbeat := func() {
		if ctx.Err() != nil {
			return
		}
		capabilities, err := bridgeCapabilities(ctx, options)
		if err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "ComfyUI Bridge 能力扫描失败：%v\n", err)
			}
			return
		}
		if err := requestBridgeJSONContext(ctx, options, http.MethodPost, options.Server+"/api/bridge/comfy/heartbeat", jsonMap{"capabilities": capabilities}, nil); err != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "ComfyUI Bridge 心跳失败：%v\n", err)
		}
	}
	heartbeat()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			heartbeat()
		}
	}
}

func bridgeCapabilities(ctx context.Context, options bridgeOptions) (jsonMap, error) {
	workflows, err := listWorkflowFiles(options)
	if err != nil {
		return nil, err
	}
	return jsonMap{
		"comfyUrl":    options.Comfy,
		"workflowDir": workflowRoot(options),
		"comfyOnline": checkComfyUI(ctx, options.Comfy),
		"workflows":   workflows,
	}, nil
}

func sleepContext(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
