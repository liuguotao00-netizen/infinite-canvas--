package payment

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/platform/config"
)

var (
	rpcTestStubOnce sync.Once
	rpcTestStubPath string
	rpcTestStubErr  error
)

const rpcTestStubSource = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	_, _ = io.ReadAll(os.Stdin)
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	switch name {
	case "provider-ok":
		fmt.Println(` + "`" + `{"ok":true}` + "`" + `)
	case "provider-stderr":
		chunk := strings.Repeat("0", 100)
		for i := 0; i < 1200; i++ {
			_, _ = os.Stderr.WriteString(chunk)
		}
		fmt.Println(` + "`" + `{"ok":true}` + "`" + `)
	case "provider-sleep":
		time.Sleep(2 * time.Second)
		fmt.Println(` + "`" + `{"ok":true}` + "`" + `)
	case "provider-fork-sleep":
		// 派生继承 stdout/stderr 管道的孙进程，验证 Setpgid + 进程组 SIGKILL 能完整回收避免槽位泄漏。
		child := exec.Command("/bin/sleep", "30")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		_ = child.Start()
		time.Sleep(30 * time.Second)
		fmt.Println(` + "`" + `{"ok":true}` + "`" + `)
	case "provider-large-bill":
		type rec struct {
			MerchantOrderNo string ` + "`" + `json:"MerchantOrderNo"` + "`" + `
			ProviderTradeNo string ` + "`" + `json:"ProviderTradeNo"` + "`" + `
			ProviderStatus  string ` + "`" + `json:"ProviderStatus"` + "`" + `
			AmountFen       int64  ` + "`" + `json:"AmountFen"` + "`" + `
			Currency        string ` + "`" + `json:"Currency"` + "`" + `
		}
		// 生成超过 2 MiB（约 3 MiB）的合法日账单 JSON 响应，验证 download_trade_bill 不被 2 MiB 上限截断。
		records := make([]rec, 0, 22000)
		for i := 0; i < 22000; i++ {
			records = append(records, rec{
				MerchantOrderNo: fmt.Sprintf("pay-large-%06d", i),
				ProviderTradeNo: fmt.Sprintf("trade-large-%06d", i),
				ProviderStatus:  "TRADE_SUCCESS",
				AmountFen:       100,
				Currency:        "CNY",
			})
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": true, "data": records})
	case "provider-oversized":
		_, _ = os.Stdout.WriteString(strings.Repeat("x", 2100000) + "\n")
	case "provider-temp-err":
		fmt.Println(` + "`" + `{"ok":false,"code":"wechat_transport_error","message":"上游超时","temporary":true}` + "`" + `)
	case "provider-reject-err":
		fmt.Println(` + "`" + `{"ok":false,"code":"INVALID_REQUEST","message":"参数非法"}` + "`" + `)
	default:
		fmt.Println(` + "`" + `{"ok":false,"code":"unknown_stub","message":"unknown stub"}` + "`" + `)
	}
}
`

// binaryProvider 编译一次原生平台 Mach-O/ELF/PE 测试二进制并按模式名复制，
// 严格通过 validatePaymentExecutablePlatform 的平台二进制白名单校验。
func binaryProvider(t *testing.T, mode string) *RPCProvider {
	t.Helper()
	rpcTestStubOnce.Do(func() {
		dir, err := os.MkdirTemp("", "payment-rpc-stub-*")
		if err != nil {
			rpcTestStubErr = err
			return
		}
		src := filepath.Join(dir, "main.go")
		if err := os.WriteFile(src, []byte(rpcTestStubSource), 0o600); err != nil {
			rpcTestStubErr = err
			return
		}
		ext := ""
		if runtime.GOOS == "windows" {
			ext = ".exe"
		}
		out := filepath.Join(dir, "stub"+ext)
		cmd := exec.Command("go", "build", "-o", out, src)
		if output, err := cmd.CombinedOutput(); err != nil {
			rpcTestStubErr = errors.New(string(output) + ": " + err.Error())
			return
		}
		rpcTestStubPath = out
	})
	if rpcTestStubErr != nil {
		t.Fatalf("build rpc stub binary: %v", rpcTestStubErr)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	target := filepath.Join(t.TempDir(), mode+ext)
	raw, err := os.ReadFile(rpcTestStubPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	provider, err := NewExecRPCProvider(Descriptor{ID: "test-provider", PluginID: "test-plugin", PluginVersion: "1.0.0"}, target)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func TestRPCProviderConcurrentCallsAreRaceFree(t *testing.T) {
	provider := binaryProvider(t, "provider-ok")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if err := provider.ValidateConfig(Config{"appId": "a"}); err != nil {
					t.Errorf("concurrent call failed: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestRPCProviderReadsLargeStderrConcurrently(t *testing.T) {
	provider := binaryProvider(t, "provider-stderr")
	if err := provider.ValidateConfig(Config{}); err != nil {
		t.Fatalf("large stderr should not deadlock: %v", err)
	}
}

func TestRPCProviderTimeoutKillsProcess(t *testing.T) {
	provider := binaryProvider(t, "provider-sleep")
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := provider.QueryOrder(ctx, Config{}, QueryRequest{MerchantOrderNo: "m1"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "plugin_timeout" {
		t.Fatalf("timeout error = %#v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("timeout took too long: %s", time.Since(start))
	}
}

func TestRPCProviderRejectsOversizedOutput(t *testing.T) {
	provider := binaryProvider(t, "provider-oversized")
	err := provider.ValidateConfig(Config{})
	if err == nil || !strings.Contains(err.Error(), "超过安全限制") {
		t.Fatalf("oversized output error = %v", err)
	}
}

func TestEnsurePluginBinaryRejectsInvalidNameAndProductionBuild(t *testing.T) {
	if _, err := ResolvePluginCommand("Bad_Name!"); err == nil {
		t.Fatal("invalid plugin name must be rejected before env/build")
	}
	if _, err := resolvePluginCommand("../evil"); err == nil {
		t.Fatal("path traversal plugin name must be rejected")
	}
	previous := config.Cfg.PaymentPluginDevBuild
	config.Cfg.PaymentPluginDevBuild = false
	t.Cleanup(func() { config.Cfg.PaymentPluginDevBuild = previous })
	if _, err := ensurePluginBinary("alipay-page"); err == nil || !strings.Contains(err.Error(), "禁止运行时构建") {
		t.Fatalf("default build denial error = %v", err)
	}
	t.Setenv("APP_ENV", "production")
	config.Cfg.PaymentPluginDevBuild = true
	if _, err := ensurePluginBinary("alipay-page"); err == nil || !strings.Contains(err.Error(), "禁止运行时构建") {
		t.Fatalf("production build denial error = %v", err)
	}
}

func TestRPCProviderPropagatesTemporaryFlagFromPluginResponse(t *testing.T) {
	t.Run("temporary=true 瞬态失败透传给宿主", func(t *testing.T) {
		provider := binaryProvider(t, "provider-temp-err")
		_, err := provider.CreateOrder(context.Background(), Config{}, CreateRequest{MerchantOrderNo: "m-temp-1", AmountFen: 100, Currency: "CNY"})
		var providerErr *ProviderError
		if !errors.As(err, &providerErr) {
			t.Fatalf("expected ProviderError, got %#v", err)
		}
		if !providerErr.Temporary || providerErr.Code != "wechat_transport_error" {
			t.Fatalf("providerErr = %+v, want Temporary=true Code=wechat_transport_error", providerErr)
		}
	})

	t.Run("temporary=false 确定拒绝保持非瞬态", func(t *testing.T) {
		provider := binaryProvider(t, "provider-reject-err")
		_, err := provider.CreateOrder(context.Background(), Config{}, CreateRequest{MerchantOrderNo: "m-rej-1", AmountFen: 100, Currency: "CNY"})
		var providerErr *ProviderError
		if !errors.As(err, &providerErr) {
			t.Fatalf("expected ProviderError, got %#v", err)
		}
		if providerErr.Temporary || providerErr.Code != "INVALID_REQUEST" {
			t.Fatalf("providerErr = %+v, want Temporary=false Code=INVALID_REQUEST", providerErr)
		}
	})
}

func TestCheckoutPinnedRejectsEmptyCurrencyFailClosed(t *testing.T) {
	provider := binaryProvider(t, "provider-ok")
	if _, err := CheckoutPinned(context.Background(), provider, Config{"siteOrigin": "https://example.com"}, "alipay-page-pay", "cfg-1", "mch-1", "测试", "  ", "", "", 100, time.Now().Add(time.Minute)); err == nil || !strings.Contains(err.Error(), "币种") {
		t.Fatalf("empty currency must fail closed, got %v", err)
	}
}

func TestRPCProviderDownloadTradeBillAllowsLargeOutputOver2MiB(t *testing.T) {
	provider := binaryProvider(t, "provider-large-bill")
	records, err := provider.DownloadTradeBill(context.Background(), Config{}, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("DownloadTradeBill > 2 MiB failed: %v", err)
	}
	if len(records) != 22000 {
		t.Fatalf("len(records) = %d, want 22000", len(records))
	}
	if records[21999].MerchantOrderNo != "pay-large-021999" {
		t.Fatalf("last record = %+v", records[21999])
	}
}

func TestRPCProviderTimeoutKillsProcessGroupAndReleasesSlot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Setpgid process group test requires Unix")
	}
	sem := make(chan struct{}, 1)
	slow := binaryProvider(t, "provider-fork-sleep")
	slow.SetConcurrencyLimiter(sem)
	okProvider := binaryProvider(t, "provider-ok")
	okProvider.SetConcurrencyLimiter(sem)

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := slow.QueryOrder(ctx, Config{}, QueryRequest{MerchantOrderNo: "m-pgid-1"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "plugin_timeout" {
		t.Fatalf("expected plugin_timeout, got %#v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("process group kill took too long (grandchild held pipe?): %s", elapsed)
	}
	// 并发槽位必须立即释放，后续调用不得被死占阻塞。
	if err := okProvider.ValidateConfig(Config{}); err != nil {
		t.Fatalf("concurrency slot leaked after process group timeout: %v", err)
	}
}
