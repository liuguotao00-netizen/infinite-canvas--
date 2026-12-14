package sms

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	dysmsapi "github.com/alibabacloud-go/dysmsapi-20170525/v3/client"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/profile"
	sms "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/sms/v20210111"
	"mfncanvas/internal/model"
)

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

// Send 向手机号发送验证码，provider 为 aliyun 或 tencent。
func Send(provider string, vendor model.SmsVendorSetting, phone string, templateID string, code string) (latencyMs int64, err error) {
	start := time.Now()
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "aliyun":
		err = sendAliyun(vendor, phone, templateID, code)
	case "tencent":
		err = sendTencent(vendor, phone, templateID, code)
	default:
		err = fmt.Errorf("不支持的短信厂商: %s", provider)
	}
	return time.Since(start).Milliseconds(), err
}

func sendAliyun(vendor model.SmsVendorSetting, phone string, templateID string, code string) error {
	cfg := &openapi.Config{
		AccessKeyId:     &vendor.AccessKeyID,
		AccessKeySecret: &vendor.AccessKeySecret,
	}
	region := strings.TrimSpace(vendor.Region)
	if region == "" {
		region = "cn-hangzhou"
	}
	cfg.Endpoint = &[]string{"dysmsapi.aliyuncs.com"}[0]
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
	resp, err := client.SendSms(request)
	if err != nil {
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

func sendTencent(vendor model.SmsVendorSetting, phone string, templateID string, code string) error {
	credential := common.NewCredential(vendor.AccessKeyID, vendor.AccessKeySecret)
	region := strings.TrimSpace(vendor.Region)
	if region == "" {
		region = "ap-guangzhou"
	}
	cpf := profile.NewClientProfile()
	client, err := sms.NewClient(credential, region, cpf)
	if err != nil {
		return err
	}
	request := sms.NewSendSmsRequest()
	request.SmsSdkAppId = &vendor.SDKAppID
	request.SignName = &vendor.SignName
	request.TemplateId = &templateID
	request.TemplateParamSet = common.StringPtrs([]string{code})
	request.PhoneNumberSet = common.StringPtrs([]string{"+86" + phone})
	_, err = client.SendSmsWithContext(context.Background(), request)
	return humanizeSendError(err)
}