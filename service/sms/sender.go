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
	"mfncanvas/model"
)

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
		return err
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
	return err
}