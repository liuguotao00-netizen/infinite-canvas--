package payment

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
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
	// pluginRPCBillMaxOutput 与插件侧 maxTradeBillBytes / maxTradeBillRecords / maxTradeBillRPCBytes 对齐，
	// 防止日对账 JSON 输出超限被宿主静默 SIGKILL。
	pluginRPCBillMaxOutput = 32 << 20
	pluginRPCTimeout       = 30 * time.Second
	pluginRPCBillTimeout   = 2 * time.Minute
	defaultRPCConcurrency  = 16
)

func rpcLimitsForOperation(operation string) (int64, time.Duration) {
	if strings.TrimSpace(operation) == "download_trade_bill" {
		return pluginRPCBillMaxOutput, pluginRPCBillTimeout
	}
	return pluginRPCMaxOutput, pluginRPCTimeout
}

var paymentPluginNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// RPCProvider 宿主侧 yingce.payment/v1 进程 ABI；禁止进程内回退。
// command 在构造期解析为只读字段，避免并发调用竞态；
// sem 为由注册表装配层共享注入的有界信号量，限制全进程支付插件子进程总并发数。
type RPCProvider struct {
	descriptor Descriptor
	command    string
	dir        string
	sem        chan struct{}
}

// SetConcurrencyLimiter 注入共享有界信号量，供插件注册表统一控制所有支付插件子进程的全局并发上限。
func (p *RPCProvider) SetConcurrencyLimiter(sem chan struct{}) {
	if p != nil && sem != nil {
		p.sem = sem
	}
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
	command, err := ResolveRPCBackendPath(packageDir, entry)
	if err != nil {
		return nil, err
	}
	command, err = filepath.Abs(command)
	if err != nil {
		return nil, err
	}
	return &RPCProvider{descriptor: descriptor, command: command, dir: packageDir, sem: make(chan struct{}, defaultRPCConcurrency)}, nil
}

func NewExecRPCProvider(descriptor Descriptor, command string) (*RPCProvider, error) {
	command = strings.TrimSpace(command)
	if strings.TrimSpace(descriptor.ID) == "" || command == "" {
		return nil, errors.New("payment RPC provider requires id and command")
	}
	return &RPCProvider{descriptor: descriptor, command: command, sem: make(chan struct{}, defaultRPCConcurrency)}, nil
}

func (p *RPCProvider) Descriptor() Descriptor { return p.descriptor }

func (p *RPCProvider) ValidateConfig(config Config) error {
	ctx, cancel := kernel.BoundedContext(pluginRPCTimeout)
	defer cancel()
	return p.call(ctx, rpcRequest{Version: pluginRPCVersion, Operation: "validate_config", Config: config}, nil)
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
	OK        bool            `json:"ok"`
	Error     string          `json:"error,omitempty"`
	Code      string          `json:"code,omitempty"`
	Message   string          `json:"message,omitempty"`
	Temporary bool            `json:"temporary,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// executable 只读返回构造期解析好的可执行路径，禁止运行期写入字段。
func (p *RPCProvider) executable() (string, error) {
	if p == nil {
		return "", errors.New("payment plugin runtime is unavailable")
	}
	command := strings.TrimSpace(p.command)
	if command == "" {
		return "", errors.New("payment plugin executable is missing")
	}
	return command, nil
}

func (p *RPCProvider) startError(cause error) *ProviderError {
	providerErr := classifyPaymentPluginStartError(cause)
	command := ""
	if p != nil {
		command = strings.TrimSpace(p.command)
	}
	slog.Warn(fmt.Sprintf(
		"payment plugin executable failed: provider=%q plugin=%q host=%s/%s command=%q code=%s error=%v",
		p.descriptor.ID, p.descriptor.PluginID, runtime.GOOS, runtime.GOARCH, command, providerErr.Code, cause,
	))
	return providerErr
}

type pluginReadResult struct {
	data []byte
	err  error
}

func (p *RPCProvider) call(ctx context.Context, request rpcRequest, output any) error {
	if p == nil {
		return errors.New("payment plugin runtime is unavailable")
	}
	if p.sem != nil {
		select {
		case p.sem <- struct{}{}:
			defer func() { <-p.sem }()
		case <-ctx.Done():
			return &ProviderError{Code: "plugin_timeout", Message: "支付插件并发排队超时", Temporary: true, Cause: ctx.Err()}
		}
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

	maxOutput, rpcTimeout := rpcLimitsForOperation(request.Operation)
	runCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, command)
	configurePaymentPluginCmd(cmd)
	cmd.Dir = p.dir
	cmd.Env = paymentPluginCommandEnv()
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
	stdoutCh := make(chan pluginReadResult, 1)
	stderrCh := make(chan pluginReadResult, 1)
	var killOnce sync.Once
	killProcess := func() {
		killOnce.Do(func() {
			_ = killPaymentPluginProcessGroup(cmd.Process)
		})
	}
	go func() {
		var buf bytes.Buffer
		_, readErr := io.Copy(&buf, io.LimitReader(stdout, maxOutput+1))
		data := buf.Bytes()
		if int64(len(data)) > maxOutput {
			readErr = errors.New("支付插件响应超过安全限制")
			cancel()
			killProcess()
		}
		stdoutCh <- pluginReadResult{data: data, err: readErr}
	}()
	go func() {
		// stdout 与 stderr 必须并发读取，避免任一管道写满导致插件进程阻塞。
		captured, readErr := io.ReadAll(io.LimitReader(stderrPipe, 64<<10))
		_, _ = io.Copy(io.Discard, stderrPipe)
		_ = captured
		stderrCh <- pluginReadResult{err: readErr}
	}()

	stdoutResult := <-stdoutCh
	stderrResult := <-stderrCh
	waitErr := cmd.Wait()
	if stdoutResult.err != nil && !errors.Is(stdoutResult.err, io.EOF) {
		if runCtx.Err() != nil && int64(len(stdoutResult.data)) > maxOutput {
			return errors.New("支付插件响应超过安全限制")
		}
		if runCtx.Err() != nil {
			return &ProviderError{Code: "plugin_timeout", Message: "支付插件执行超时", Temporary: true, Cause: runCtx.Err()}
		}
		return &ProviderError{Code: "plugin_read_failed", Message: "读取支付插件响应失败", Temporary: true, Cause: stdoutResult.err}
	}
	_ = stderrResult
	data := stdoutResult.data
	if int64(len(data)) > maxOutput {
		return errors.New("支付插件响应超过安全限制")
	}
	if ctx.Err() != nil {
		return &ProviderError{Code: "plugin_timeout", Message: "支付插件执行超时", Temporary: true, Cause: ctx.Err()}
	}
	if runCtx.Err() != nil {
		return &ProviderError{Code: "plugin_timeout", Message: "支付插件执行超时", Temporary: true, Cause: runCtx.Err()}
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
		providerErr := &ProviderError{Code: response.Code, Message: message, Temporary: response.Temporary}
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

func ResolvePluginCommand(name string) (string, error) {
	return resolvePluginCommand(name)
}

func validPaymentPluginName(name string) bool {
	return paymentPluginNamePattern.MatchString(strings.TrimSpace(name))
}

func resolvePluginCommand(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !validPaymentPluginName(name) {
		return "", fmt.Errorf("支付插件名称不合法：%q", name)
	}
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
	name = strings.TrimSpace(name)
	if !validPaymentPluginName(name) {
		return "", fmt.Errorf("支付插件名称不合法：%q", name)
	}
	if !config.Cfg.PaymentPluginDevBuild || config.IsProduction() {
		return "", fmt.Errorf("支付插件二进制不存在，生产环境禁止运行时构建；开发环境需显式设置 PAYMENT_PLUGIN_DEV_BUILD=1")
	}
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
	// 构建到同目录唯一临时文件后再原子重命名，避免包级全局锁与并发写入半成品二进制。
	tempFile, err := os.CreateTemp(outDir, "payment-"+name+"-*.tmp")
	if err != nil {
		return "", err
	}
	tempPath := tempFile.Name()
	_ = tempFile.Close()
	// 先生成唯一临时路径再删除占位文件，让 go build 自行创建带可执行权限的产物。
	_ = os.Remove(tempPath)
	defer os.Remove(tempPath)
	pkg := "./cmd/payment-" + name
	cmd := exec.Command("go", "build", "-o", tempPath, pkg)
	cmd.Dir = wd
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("构建支付插件 %s 失败: %s", name, kernel.TruncateRunes(strings.TrimSpace(msg), 300))
	}
	if err := os.Rename(tempPath, outPath); err != nil {
		return "", err
	}
	return outPath, nil
}
