package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/pluginruntime"
)

var (
	checkoutRPCStubOnce sync.Once
	checkoutRPCStubPath string
	checkoutRPCStubErr  error
)

const checkoutRPCStubSource = `package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	body, _ := io.ReadAll(os.Stdin)
	if strings.Contains(string(body), "validate_config") {
		fmt.Println(` + "`" + `{"ok":true}` + "`" + `)
		return
	}
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	switch name {
	case "rpc-temp":
		fmt.Println(` + "`" + `{"ok":false,"code":"wechat_transport_error","message":"网络超时","temporary":true}` + "`" + `)
	case "rpc-reject":
		fmt.Println(` + "`" + `{"ok":false,"code":"INVALID_REQUEST","message":"参数错误"}` + "`" + `)
	default:
		fmt.Println(` + "`" + `{"ok":false,"code":"unknown","message":"unknown"}` + "`" + `)
	}
}
`

func buildCheckoutRPCStub(t *testing.T, mode string) string {
	t.Helper()
	checkoutRPCStubOnce.Do(func() {
		dir, err := os.MkdirTemp("", "checkout-rpc-stub-*")
		if err != nil {
			checkoutRPCStubErr = err
			return
		}
		src := filepath.Join(dir, "main.go")
		if err := os.WriteFile(src, []byte(checkoutRPCStubSource), 0o600); err != nil {
			checkoutRPCStubErr = err
			return
		}
		ext := ""
		if runtime.GOOS == "windows" {
			ext = ".exe"
		}
		out := filepath.Join(dir, "stub"+ext)
		cmd := exec.Command("go", "build", "-o", out, src)
		if output, err := cmd.CombinedOutput(); err != nil {
			checkoutRPCStubErr = errors.New(string(output) + ": " + err.Error())
			return
		}
		checkoutRPCStubPath = out
	})
	if checkoutRPCStubErr != nil {
		t.Fatalf("build checkout rpc stub: %v", checkoutRPCStubErr)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	target := filepath.Join(t.TempDir(), mode+ext)
	raw, err := os.ReadFile(checkoutRPCStubPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	return target
}

// 只有渠道明确（非临时）拒绝才可立即关单返还库存；超时/临时错误/ctx 取消可能已建单，必须保留 create_failed。
func TestCheckoutRejectedBeforeSubmit(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"explicit rejection", &payment.ProviderError{Code: "INVALID_PARAM", Message: "参数错误"}, true},
		{"temporary plugin timeout", &payment.ProviderError{Code: "plugin_timeout", Temporary: true}, false},
		{"context deadline", context.DeadlineExceeded, false},
		{"wrapped cancel", errors.Join(errors.New("x"), context.Canceled), false},
		{"unknown plain error", errors.New("network reset"), false},
	}
	for _, c := range cases {
		if got := checkoutRejectedBeforeSubmit(c.err); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

// HIGH-01 端到端回归：支付插件 RPC 输出 temporary=true（如网络超时/5xx）时，
// 宿主必须保留 create_failed 等待查单并保持库存占用；明确业务拒绝（temporary=false）才立即关单返还库存。
func TestCreatePaymentOrderRPCProviderTemporaryErrorKeepsCreateFailed(t *testing.T) {
	runCase := func(t *testing.T, mode string, wantStatus paymentdto.PaymentOrderStatus, wantStock int) {
		t.Helper()
		store := openPaymentTestStore(t)
		now := paymentNowUTC()
		user := usersdto.User{ID: "u-rpc-temp", Username: "rpc-temp", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
		if err := store.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
		product := billingdto.TopupProduct{
			ID: "prod-inv-rpc", Name: "限量包", Kind: billingdto.TopupProductKindCredits, Enabled: true,
			Currency: "CNY", AmountFen: 100, CreditsMicrocredits: 1_000_000,
			SaleStrategy: billingdto.TopupSaleStrategyInventory, StockTotal: 1, StockRemaining: 1, UpdatedAt: now,
		}
		seedTopupProduct(t, store, product)

		binaryPath := buildCheckoutRPCStub(t, mode)
		rpcProvider, err := payment.NewExecRPCProvider(payment.Descriptor{
			ID: "wechat-native", PluginID: "official-payment-wechat-native", PluginVersion: "1.0.0", Name: "微信支付", CheckoutMode: "qr_code",
		}, binaryPath)
		if err != nil {
			t.Fatal(err)
		}
		registry, err := payment.NewRegistry(rpcProvider)
		if err != nil {
			t.Fatal(err)
		}
		center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(func(string, []pluginruntime.PaymentPluginSpec) (pluginruntime.PaymentBuildResult, error) {
			return pluginruntime.PaymentBuildResult{Registry: registry, Invalid: map[string]string{}, Digests: map[string]string{}}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		cfgValues := payment.Config{"siteOrigin": "https://canvas.example.com"}
		cipher, err := payment.ConfigCipher(cfgValues)
		if err != nil {
			t.Fatal(err)
		}
		plain, _ := json.Marshal(cfgValues)
		digest := sha256.Sum256(plain)
		cfgRow := &paymentmodel.PaymentProviderConfig{
			ID: "ppc-rpc-temp", ProviderID: "wechat-native", PluginID: "official-payment-wechat-native", PluginVersion: "1.0.0",
			Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), CreatedAt: now,
		}
		if err := paymentrepository.NewStore(store).CreatePaymentProviderConfig(cfgRow); err != nil {
			t.Fatal(err)
		}

		svc := New(store, center)
		if _, err := svc.CreatePaymentOrderContext(context.Background(), user.ID, paymentsvc.CreatePaymentOrderRequest{
			ProductID: product.ID, ProviderID: "wechat-native", IdempotencyKey: "idem-rpc-temp",
		}); err == nil {
			t.Fatal("expected create order error")
		}
		var order paymentmodel.PaymentOrder
		if err := store.Where("user_id = ? AND idempotency_key = ?", user.ID, "idem-rpc-temp").First(&order).Error; err != nil {
			t.Fatal(err)
		}
		if order.Status != wantStatus {
			t.Fatalf("order status = %q, want %q", order.Status, wantStatus)
		}
		var remaining int
		if err := store.Table("topup_products").Where("id = ?", product.ID).Select("stock_remaining").Scan(&remaining).Error; err != nil {
			t.Fatal(err)
		}
		if remaining != wantStock {
			t.Fatalf("stock_remaining = %d, want %d", remaining, wantStock)
		}
	}

	t.Run("瞬态超时 temporary=true 保留 create_failed 且不退库存", func(t *testing.T) {
		runCase(t, "rpc-temp", paymentdto.PaymentOrderStatusCreateFailed, 0)
	})
	t.Run("明确业务拒绝 temporary=false 立即关单并退库存", func(t *testing.T) {
		runCase(t, "rpc-reject", paymentdto.PaymentOrderStatusClosed, 1)
	})
}
