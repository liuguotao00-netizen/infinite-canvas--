package main

import (
	"os"
	"time"

	"mfncanvas/internal/platform/outbound"
	paymentplugins "mfncanvas/payment-plugins"
)

func main() {
	pool := outbound.NewPool()
	defer pool.Close()
	provider := paymentplugins.NewWeChatProvider(pool.OutboundHTTPClient(25*time.Second), "https://api.mch.weixin.qq.com")
	if err := paymentplugins.RunRPC(provider, os.Stdin, os.Stdout); err != nil {
		os.Exit(1)
	}
}
