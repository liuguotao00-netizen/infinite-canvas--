package payment

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	paymentsdk "mfncanvas/payment-sdk"
)

const (
	pluginRPCVersion   = "yingce.payment/v1"
	pluginRPCMaxOutput = 2 << 20
	pluginRPCTimeout   = 30 * time.Second
)

// RPCProvider 宿主侧 yingce.payment/v1 进程 ABI；禁止进程内回退。
type RPCProvider struct {
	descriptor Descriptor
	entry      string
	command    string
	dir        string
}

func NewRPCProvider(descriptor Descriptor, packageDir, entry string) (*RPCProvider, error) {
	if strings.TrimSpace(descriptor.ID) == "" || strings.TrimSpace(descriptor.PluginID) == "" {
		return nil, errors.New("payment plugin descriptor requires id and plugin id")
	}
	if filepath.IsAbs(entry) || path.Clean(entry) != entry || !strings.HasPrefix(entry, "backend/") {
		return nil, errors.New("payment plugin entry must be relative to backend/")
	}
	if strings.TrimSpace(packageDir) == "" {
		return nil, errors.New("payment plugin package directory is empty")
	}
	packageDir, err := filepath.Abs(packageDir)
	if err != nil {
		return nil, fmt.Errorf("payment plugin package directory is invalid: %w", err)
	}
	return &RPCProvider{descriptor: descriptor, entry: entry, dir: packageDir}, nil
}

func NewExecRPCProvider(descriptor Descriptor, command string) (*RPCProvider, error) {
	if strings.TrimSpace(descriptor.ID) == "" || strings.TrimSpace(command) == "" {
		return nil, errors.New("payment RPC provider requires id and command")
	}
	return &RPCProvider{descriptor: descriptor, command: command}, nil
}

func (p *RPCProvider) Descriptor() Descriptor { return p.descriptor }

func (p *RPCProvider) ValidateConfig(config Config) error {
	return p.call(context.Background(), rpcRequest{Version: pluginRPCVersion, Operation: "validate_config", Config: config}, nil)
}

func (p *RPCProvider) CreateOrder(ctx context.Context, config Config, request CreateRequest) (CheckoutResult, error) {
	var out CheckoutResult
	err := p.call(ctx, rpcRequest{Version: pluginRPCVersion, Operation: "create_order", Config: config, Request: request}, &out)
	return out, err
}

func (p *RPCProvider) QueryOrder(ctx context.Context, config Config, request QueryRequest) (Result, error) {
	var out Result
	err := p.call(ctx, rpcRequest{Version: pluginRPCVersion, Operation: "query_order", Config: config, Request: request}, &out)
	return out, err
}

func (p *RPCProvider) CloseOrder(ctx context.Context, config Config, request CloseRequest) (Result, error) {
	var out Result
	err := p.call(ctx, rpcRequest{Version: pluginRPCVersion, Operation: "close_order", Config: config, Request: request}, &out)
	return out, err
}

func (p *RPCProvider) VerifyNotification(ctx context.Context, config Config, headers http.Header, rawBody []byte) (Notification, error) {
	var out Notification
	err := p.call(ctx, rpcRequest{
		Version: pluginRPCVersion, Operation: "verify_notification", Config: config,
		Headers: map[string][]string(headers), Body: base64.StdEncoding.EncodeToString(rawBody),
	}, &out)
	return out, err
}

func (p *RPCProvider) DownloadTradeBill(ctx context.Context, config Config, billDate time.Time) ([]BillRecord, error) {
	var out []BillRecord
	err := p.call(ctx, rpcRequest{
		Version: pluginRPCVersion, Operation: "download_trade_bill", Config: config,
		BillDate: billDate.Format("2006-01-02"),
	}, &out)
	return out, err
}

type rpcRequest struct {
	Version   string              `json:"version"`
	Operation string              `json:"operation"`
	Config    Config              `json:"config,omitempty"`
	Request   any                 `json:"request,omitempty"`
	Headers   map[string][]string `json:"headers,omitempty"`
	Body      string              `json:"bodyBase64,omitempty"`
	BillDate  string              `json:"billDate,omitempty"`
}

type rpcResponse struct {
	OK      bool            `json:"ok"`
	Error   string          `json:"error,omitempty"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (p *RPCProvider) executable() (string, error) {
	if p == nil {
		return "", errors.New("payment plugin runtime is unavailable")
	}
	if strings.TrimSpace(p.command) != "" {
		return p.command, nil
	}
	command, err := ResolveRPCBackendPath(p.dir, p.entry)
	if err != nil {
		return "", err
	}
	command, err = filepath.Abs(command)
	if err != nil {
		return "", err
	}
	p.command = command
	return command, nil
}

func (p *RPCProvider) startError(cause error) *ProviderError {
	providerErr := classifyPaymentPluginStartError(cause)
	command := strings.TrimSpace(p.command)
	if command == "" {
		command, _ = ResolveRPCBackendPath(p.dir, p.entry)
	}
	log.Printf(
		"payment plugin executable failed: provider=%q plugin=%q host=%s/%s command=%q code=%s error=%v",
		p.descriptor.ID, p.descriptor.PluginID, runtime.GOOS, runtime.GOARCH, command, providerErr.Code, cause,
	)
	return providerErr
}

func (p *RPCProvider) call(ctx context.Context, request rpcRequest, output any) error {
	if p == nil {
		return errors.New("payment plugin runtime is unavailable")
	}
	command, err := p.executable()
	if err != nil {
		return p.startError(err)
	}
	info, err := os.Stat(command)
	if err != nil {
		return p.startError(err)
	}
	if info.IsDir() {
		return p.startError(fmt.Errorf("payment plugin executable is a directory: %w", syscall.EACCES))
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return p.startError(fmt.Errorf("payment plugin executable has no execute bit: %w", syscall.EACCES))
	}
	if err := validatePaymentExecutablePlatform(command); err != nil {
		return p.startError(err)
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	ctx, cancel := context.WithTimeout(ctx, pluginRPCTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command)
	if strings.TrimSpace(p.dir) != "" {
		cmd.Dir = p.dir
		cmd.Env = paymentPluginCommandEnv()
	}
	cmd.Stdin = bytes.NewReader(payload)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return p.startError(err)
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, pluginRPCMaxOutput+1))
	_, _ = io.ReadAll(io.LimitReader(stderrPipe, 64<<10))
	waitErr := cmd.Wait()
	if readErr != nil {
		return &ProviderError{Code: "plugin_read_failed", Message: "读取支付插件响应失败", Temporary: true, Cause: readErr}
	}
	if len(data) > pluginRPCMaxOutput {
		return errors.New("支付插件响应超过安全限制")
	}
	if ctx.Err() != nil {
		return &ProviderError{Code: "plugin_timeout", Message: "支付插件执行超时", Temporary: true, Cause: ctx.Err()}
	}
	if waitErr != nil {
		return &ProviderError{Code: "plugin_process_failed", Message: "支付插件进程异常退出", Temporary: true, Cause: waitErr}
	}

	var response rpcResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return &ProviderError{Code: "plugin_invalid_response", Message: "支付插件返回了无效响应", Temporary: true, Cause: err}
	}
	if !response.OK {
		message := response.Message
		if message == "" {
			message = response.Error
		}
		if message == "" {
			message = "支付插件返回失败"
		}
		providerErr := &ProviderError{Code: response.Code, Message: message}
		switch response.Code {
		case paymentsdk.RPCCodeOrderNotFound:
			providerErr.Cause = ErrOrderNotFound
		case paymentsdk.RPCCodeOrderNotPaid:
			providerErr.Cause = ErrOrderNotPaid
		case paymentsdk.RPCCodeTradeBillNotFound:
			providerErr.Cause = ErrTradeBillNotFound
		}
		return providerErr
	}
	if output == nil || len(response.Data) == 0 {
		return nil
	}
	return json.Unmarshal(response.Data, output)
}

func truncateRunes(value string, max int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max])
}

var (
	pluginBuildMu sync.Mutex
)

func ResolvePluginCommand(name string) (string, error) {
	return resolvePluginCommand(name)
}

func resolvePluginCommand(name string) (string, error) {
	envKey := "PAYMENT_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_CMD"
	if value := strings.TrimSpace(os.Getenv(envKey)); value != "" {
		return value, nil
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	binName := "payment-" + name + ext
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, binName),
			filepath.Join(dir, "bin", binName),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "bin", binName),
			filepath.Join(wd, binName),
		)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			abs, _ := filepath.Abs(candidate)
			return abs, nil
		}
	}
	return ensurePluginBinary(name)
}

func ensurePluginBinary(name string) (string, error) {
	pluginBuildMu.Lock()
	defer pluginBuildMu.Unlock()

	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	outDir := filepath.Join(wd, "bin")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	outPath := filepath.Join(outDir, "payment-"+name+ext)
	if info, err := os.Stat(outPath); err == nil && !info.IsDir() {
		return outPath, nil
	}
	pkg := "./cmd/payment-" + name
	cmd := exec.Command("go", "build", "-o", outPath, pkg)
	cmd.Dir = wd
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("构建支付插件 %s 失败: %s", name, truncateRunes(msg, 300))
	}
	return outPath, nil
}

