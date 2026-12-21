package main

import "testing"

func TestRemoteAddressLoopback(t *testing.T) {
	for _, address := range []string{"127.0.0.1:5000", "[::1]:5000", "127.0.0.1"} {
		if !remoteAddressLoopback(address) {
			t.Fatalf("expected loopback for %q", address)
		}
	}
	for _, address := range []string{"192.168.1.10:5000", "10.0.0.2:1234", "8.8.8.8:80", ""} {
		if remoteAddressLoopback(address) {
			t.Fatalf("expected non-loopback for %q", address)
		}
	}
}

func TestLocalOutputRefererAllowed(t *testing.T) {
	server := "https://canvas.example.com"
	if !localOutputRefererAllowed("https://canvas.example.com/canvas/1", server) {
		t.Fatal("same-origin referer should be allowed")
	}
	if !localOutputRefererAllowed("http://127.0.0.1:3000/workspace", server) {
		t.Fatal("loopback referer should be allowed")
	}
	for _, referer := range []string{"https://evil.example/page", "null", "not-a-url", ""} {
		if localOutputRefererAllowed(referer, server) {
			t.Fatalf("referer %q should be rejected", referer)
		}
	}
}
