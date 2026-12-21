package application

import (
	outbound "mfncanvas/internal/platform/outbound"
	"net/http"
	"testing"
)

func TestSafeProxyHTTPClientRedirectLimit(t *testing.T) {
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := MediaClient{Pool: pool}

	client := svc.SafeProxyHTTPClient()
	request, err := http.NewRequest(
		http.MethodGet,
		"https://example.com/image.png",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CheckRedirect(
		request,
		make([]*http.Request, 5),
	); err != nil {
		t.Fatalf("第 5 次重定向不应被拒绝：%v", err)
	}
	if err := client.CheckRedirect(
		request,
		make([]*http.Request, 6),
	); err == nil {
		t.Fatal("超过 5 次重定向应被拒绝")
	}
}
