// 归属说明：本目录是 internal/tools 下的维护者本地诊断工具，不链接进 server 二进制，也不被生产模块引用。
// 本地探活：读取 DB 内短信配置并调用阿里云发送（会真实扣费/下发）。
// 用法（须在仓库根目录）：SMS_PROBE_PHONE=手机号 go run ./internal/tools/sms_probe
package main

import (
	"context"
	"fmt"
	"log"
	settingsdto "mfncanvas/internal/modules/settings/dto"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/outbound"

	"mfncanvas/internal/modules/auth/service/sms"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"os"
	"strings"
)

func maskID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) <= 10 {
		return id
	}
	return id[:10] + "..."
}

func main() {
	if err := config.Load(); err != nil {
		log.Fatal(err)
	}
	db, err := database.Open(config.Cfg.StorageDriver, config.Cfg.DatabaseDSN)
	if err != nil {
		log.Fatal(err)
	}
	raw, err := settingssvc.SMSConfig(db)
	closeErr := database.Close(db)
	if err == nil {
		err = closeErr
	}
	if err != nil {
		log.Fatal(err)
	}
	auth := settingssvc.NormalizeSmsAuthSetting(raw)
	provider := strings.ToLower(strings.TrimSpace(auth.Provider))
	if provider == "" {
		provider = "aliyun"
	}
	var vendor settingsdto.SmsVendorSetting
	if provider == "tencent" {
		vendor = auth.Tencent
	} else {
		vendor = auth.Aliyun
		provider = "aliyun"
	}
	templateID := strings.TrimSpace(vendor.Templates.Login)
	if templateID == "" {
		log.Fatal("登录场景模板未配置")
	}
	phone := strings.TrimSpace(os.Getenv("SMS_PROBE_PHONE"))
	if phone == "" {
		phone = "15955652322"
	}
	if vendor.AccessKeyID == "" || vendor.AccessKeySecret == "" {
		log.Fatalf("凭据缺失：accessKeyId=%q secretLen=%d", maskID(vendor.AccessKeyID), len(vendor.AccessKeySecret))
	}
	fmt.Printf("provider=%s phone=%s sign=%q template=%q ak=%s secretLen=%d\n", provider, phone, vendor.SignName, templateID, maskID(vendor.AccessKeyID), len(vendor.AccessKeySecret))
	pool := outbound.NewPool()
	defer pool.Close()
	latency, err := sms.SendContext(context.Background(), pool, provider, vendor, phone, templateID, "888888")
	if err != nil {
		log.Fatalf("发送失败 (%dms): %v", latency, err)
	}
	fmt.Printf("发送成功 latency=%dms（请查收短信验证码为 888888）\n", latency)
}
