package sms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/platform/secret"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	dysmsapi "github.com/alibabacloud-go/dysmsapi-20170525/v3/client"
	util "github.com/alibabacloud-go/tea-utils/v2/service"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/profile"
	sms "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/sms/v20210111"
)

const defaultSMSSendTimeout = 20 * time.Second

// outboundAliyunHTTPClient 将阿里云 OpenAPI SDK 的 HTTP 出站收口到 platform/outbound，
// 忽略 SDK 内部自建的裸 Transport，确保 SSRF 防护、代理策略、逐跳重定向拦截与 ctx 取消生效。
type outboundAliyunHTTPClient struct {
	ctx    context.Context
	client *http.Client
}

func (c *outboundAliyunHTTPClient) Call(request *http.Request, _ *http.Transport) (*http.Response, error) {
	if request == nil {
		return nil, fmt.Errorf("短信请求无效")
	}
	if c.ctx != nil {
		request = request.WithContext(c.ctx)
	}
	outbound.ApplyDefaultOutboundHeaders(request)
	return c.client.Do(request)
}

func smsTimeoutFromContext(ctx context.Context) time.Duration {
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining > 0 && remaining < defaultSMSSendTimeout {
				return remaining
			}
		}
	}
	return defaultSMSSendTimeout
}

// humanizeSendError 将厂商 SDK 报错转为便于后台日志排查的简短说明。
func humanizeSendError(err error) error {
	if err == nil {
		return nil
	}
	raw := err.Error()
	switch {
	case strings.Contains(raw, "InvalidAccessKeyId.Inactive"):
		return fmt.Errorf("阿里云 AccessKey 已禁用，请在 RAM 控制台启用该密钥或更换为新 Key")
	case strings.Contains(raw, "InvalidAccessKeyId.NotFound"):
		return fmt.Errorf("阿里云 AccessKey 不存在，请核对后台填写的 AccessKey ID")
	case strings.Contains(raw, "SignatureDoesNotMatch"):
		return fmt.Errorf("阿里云 AccessKey Secret 错误，请核对密钥或重新保存短信设置")
	case strings.Contains(raw, "isv.BUSINESS_LIMIT_CONTROL"):
		return fmt.Errorf("阿里云短信触发流控或频次限制，请稍后重试")
	case strings.Contains(raw, "isv.SMS_TEMPLATE_ILLEGAL"), strings.Contains(raw, "InvalidTemplateCode"):
		return fmt.Errorf("短信模板未审核通过或与 AccessKey 账号不一致")
	case strings.Contains(raw, "isv.SMS_SIGNATURE_ILLEGAL"), strings.Contains(raw, "InvalidSignName"):
		return fmt.Errorf("短信签名未审核通过或与模板/账号不一致")
	default:
		return err
	}
}

// SendContext 沿请求/worker ctx 向手机号发送验证码，provider 为 aliyun 或 tencent。
// 所有厂商 SDK HTTP 请求统一经 platform/outbound.Pool 发出，不绕过统一出站策略。
func SendContext(ctx context.Context, pool *outbound.Pool, provider string, vendor settingsdto.SmsVendorSetting, phone string, templateID string, code string) (latencyMs int64, err error) {
	start := time.Now()
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = kernel.BoundedContext(defaultSMSSendTimeout)
		defer cancel()
	}
	if pool == nil {
		localPool := outbound.NewPool()
		defer localPool.Close()
		pool = localPool
	}
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "aliyun":
		err = sendAliyun(ctx, pool, vendor, phone, templateID, code)
	case "tencent":
		err = sendTencent(ctx, pool, vendor, phone, templateID, code)
	default:
		err = fmt.Errorf("不支持的短信厂商: %s", provider)
	}
	return time.Since(start).Milliseconds(), err
}

// resolveVendorAccessKeySecret 在发送前将密文形态的 AccessKeySecret 解密为明文；
// 若上游调用方已解密为明文则直接透传，绝不把密文直接提交给短信厂商。
func resolveVendorAccessKeySecret(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, secret.CipherPrefix) {
		plain, err := secret.DecryptFor(secret.DomainAuthSmsSecret, trimmed)
		if err != nil {
			return "", fmt.Errorf("短信 AccessKey Secret 解密失败，请重新保存短信配置: %w", err)
		}
		return plain, nil
	}
	return raw, nil
}

func sendAliyun(ctx context.Context, pool *outbound.Pool, vendor settingsdto.SmsVendorSetting, phone string, templateID string, code string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	secretValue, err := resolveVendorAccessKeySecret(vendor.AccessKeySecret)
	if err != nil {
		return err
	}
	httpClient := pool.OutboundHTTPClient(smsTimeoutFromContext(ctx))
	endpoint := "dysmsapi.aliyuncs.com"
	cfg := &openapi.Config{
		AccessKeyId:     &vendor.AccessKeyID,
		AccessKeySecret: &secretValue,
		Endpoint:        &endpoint,
		HttpClient:      &outboundAliyunHTTPClient{ctx: ctx, client: httpClient},
	}
	region := strings.TrimSpace(vendor.Region)
	if region == "" {
		region = "cn-hangzhou"
	}
	client, err := dysmsapi.NewClient(cfg)
	if err != nil {
		return err
	}
	param, _ := json.Marshal(map[string]string{"code": code})
	request := &dysmsapi.SendSmsRequest{
		PhoneNumbers:  &phone,
		SignName:      &vendor.SignName,
		TemplateCode:  &templateID,
		TemplateParam: &[]string{string(param)}[0],
	}
	_ = region
	// 阿里云 SDK 未暴露 context 参数：除通过 outboundAliyunHTTPClient 绑定 ctx 外，同步按剩余 deadline 约束超时。
	runtime := &util.RuntimeOptions{}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := int(time.Until(deadline).Milliseconds())
		if remaining <= 0 {
			return ctx.Err()
		}
		runtime.ReadTimeout = &remaining
		runtime.ConnectTimeout = &remaining
	}
	resp, err := client.SendSmsWithOptions(request, runtime)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return humanizeSendError(err)
	}
	if resp.Body == nil || resp.Body.Code == nil || *resp.Body.Code != "OK" {
		msg := "短信发送失败"
		if resp.Body != nil && resp.Body.Message != nil {
			msg = *resp.Body.Message
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func sendTencent(ctx context.Context, pool *outbound.Pool, vendor settingsdto.SmsVendorSetting, phone string, templateID string, code string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	secretValue, err := resolveVendorAccessKeySecret(vendor.AccessKeySecret)
	if err != nil {
		return err
	}
	credential := common.NewCredential(vendor.AccessKeyID, secretValue)
	region := strings.TrimSpace(vendor.Region)
	if region == "" {
		region = "ap-guangzhou"
	}
	cpf := profile.NewClientProfile()
	client, err := sms.NewClient(credential, region, cpf)
	if err != nil {
		return err
	}
	// 注入 platform/outbound 的受控 RoundTripper，保证每一跳均经过 SSRF 与代理策略校验。
	httpClient := pool.OutboundHTTPClient(smsTimeoutFromContext(ctx))
	client.WithHttpTransport(httpClient.Transport)
	request := sms.NewSendSmsRequest()
	request.SmsSdkAppId = &vendor.SDKAppID
	request.SignName = &vendor.SignName
	request.TemplateId = &templateID
	request.TemplateParamSet = common.StringPtrs([]string{code})
	request.PhoneNumberSet = common.StringPtrs([]string{"+86" + phone})
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultSMSSendTimeout)
		defer cancel()
	}
	_, err = client.SendSmsWithContext(ctx, request)
	return humanizeSendError(err)
}
