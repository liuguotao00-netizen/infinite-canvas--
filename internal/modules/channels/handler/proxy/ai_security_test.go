package proxy

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func fakeAIEndpoints(t *testing.T, response *http.Response) Endpoints {
	t.Helper()
	endpoints := proxyTestEndpoints(t)
	endpoints.AiUseCases.HTTPClientForChannel = func(channelsdto.ModelChannel) *http.Client {
		return &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return response, nil
		})}
	}
	return endpoints
}

func TestAIProxyVideoEndpointRejectsOctetStream(t *testing.T) {
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/octet-stream"}, "Content-Length": []string{"5"}},
		Body:       io.NopCloser(bytes.NewReader([]byte("bytes"))),
	}
	endpoints := fakeAIEndpoints(t, response)
	request, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://upstream.example/videos/v1/content", nil)
	recorder := httptest.NewRecorder()
	endpoints.copyAIResponse(recorder, request, testProxyChannel("https://upstream.example"), apiLogContext{Context: context.Background(), Endpoint: "/videos/v1/content"}, nil)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("octet-stream video status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestAIProxyVideoRejectsUnknownSizeChunked(t *testing.T) {
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"video/mp4"}},
		Body:       io.NopCloser(bytes.NewReader([]byte("video"))),
	}
	endpoints := fakeAIEndpoints(t, response)
	request, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://upstream.example/videos/v1/content", nil)
	recorder := httptest.NewRecorder()
	endpoints.copyAIResponse(recorder, request, testProxyChannel("https://upstream.example"), apiLogContext{Context: context.Background(), Endpoint: "/videos/v1/content"}, nil)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("chunked unknown-size video status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestAIProxyVideoRejectsOversizeBeforeWritingHeaders(t *testing.T) {
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"video/mp4"}, "Content-Length": []string{"1073741825"}},
		Body:       io.NopCloser(bytes.NewReader(nil)),
	}
	endpoints := fakeAIEndpoints(t, response)
	request, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://upstream.example/videos/v1/content", nil)
	recorder := httptest.NewRecorder()
	endpoints.copyAIResponse(recorder, request, testProxyChannel("https://upstream.example"), apiLogContext{Context: context.Background(), Endpoint: "/videos/v1/content"}, nil)
	if recorder.Code != http.StatusRequestEntityTooLarge || strings.Contains(recorder.Body.String(), "video") {
		t.Fatalf("oversize video status = %d body=%q", recorder.Code, recorder.Body.String())
	}
}

type failingVideoReader struct{ sent bool }

func (r *failingVideoReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, "part"), nil
	}
	return 0, errors.New("upstream reset")
}
func (r *failingVideoReader) Close() error { return nil }

type fakeConn struct{ closed *bool }

func (c *fakeConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (c *fakeConn) Write(p []byte) (int, error)      { return len(p), nil }
func (c *fakeConn) Close() error                     { *c.closed = true; return nil }
func (c *fakeConn) LocalAddr() net.Addr              { return dummyAddr{} }
func (c *fakeConn) RemoteAddr() net.Addr             { return dummyAddr{} }
func (c *fakeConn) SetDeadline(time.Time) error      { return nil }
func (c *fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *fakeConn) SetWriteDeadline(time.Time) error { return nil }

type dummyAddr struct{}

func (dummyAddr) Network() string { return "tcp" }
func (dummyAddr) String() string  { return "127.0.0.1:0" }

type hijackRecorder struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	hijacked bool
	closed   bool
}

func (h *hijackRecorder) Header() http.Header {
	if h.header == nil {
		h.header = http.Header{}
	}
	return h.header
}
func (h *hijackRecorder) WriteHeader(code int) { h.status = code }
func (h *hijackRecorder) Write(p []byte) (int, error) {
	return h.body.Write(p)
}
func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	conn := &fakeConn{closed: &h.closed}
	return conn, bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn)), nil
}

func TestAIProxyVideoStreamFailureAbortsConnectionAfterHeaders(t *testing.T) {
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"video/mp4"}, "Content-Length": []string{"10"}},
		Body:       &failingVideoReader{},
	}
	endpoints := fakeAIEndpoints(t, response)
	request, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://upstream.example/videos/v1/content", nil)
	recorder := &hijackRecorder{}
	endpoints.copyAIResponse(recorder, request, testProxyChannel("https://upstream.example"), apiLogContext{Context: context.Background(), Endpoint: "/videos/v1/content"}, nil)
	if recorder.status != http.StatusOK || recorder.body.String() != "part" {
		t.Fatalf("partial response status=%d body=%q", recorder.status, recorder.body.String())
	}
	if !recorder.hijacked || !recorder.closed {
		t.Fatalf("truncated stream must abort connection: hijacked=%v closed=%v", recorder.hijacked, recorder.closed)
	}
}

func TestAIProxyVideoSuccessWithKnownLength(t *testing.T) {
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"video/mp4"}, "Content-Length": []string{"11"}},
		Body:       io.NopCloser(bytes.NewReader([]byte("video-bytes"))),
	}
	endpoints := fakeAIEndpoints(t, response)
	request, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://upstream.example/videos/v1/content", nil)
	recorder := httptest.NewRecorder()
	endpoints.copyAIResponse(recorder, request, testProxyChannel("https://upstream.example"), apiLogContext{Context: context.Background(), Endpoint: "/videos/v1/content"}, nil)
	if recorder.Code != http.StatusOK || recorder.Body.String() != "video-bytes" || recorder.Header().Get("Content-Length") != "" {
		t.Fatalf("video response = %d %q headers=%v", recorder.Code, recorder.Body.String(), recorder.Header())
	}
}
