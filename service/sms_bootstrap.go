package service

import "mfncanvas/service/sms"

// StartSmsWorker 启动短信异步发送 worker。
func StartSmsWorker() {
	sms.StartWorker()
}