package service

import (
	"errors"
	"io"
	"net/http"
	"os"
	"testing"
)

func countOpenFDs(t *testing.T) (int, bool) {
	t.Helper()
	for _, dir := range []string{"/dev/fd", "/proc/self/fd"} {
		entries, err := os.ReadDir(dir)
		if err == nil {
			return len(entries), true
		}
	}
	return 0, false
}

func TestLocalObjectRangeNoFDLeak(t *testing.T) {
	withTempDataDir(t)
	objectKey := "range-leak/sample.bin"
	payload := []byte("0123456789abcdef")
	if err := PutLocalObject(objectKey, payload); err != nil {
		t.Fatalf("put local object: %v", err)
	}

	// 验证 limitReadCloser.Close 确实关闭了底层 *os.File。
	path, err := LocalObjectPath(objectKey)
	if err != nil {
		t.Fatal(err)
	}
	rawFile, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rc := &limitReadCloser{Reader: io.LimitReader(rawFile, 4), Closer: rawFile}
	got, err := io.ReadAll(rc)
	if err != nil || string(got) != "0123" {
		t.Fatalf("read=%q err=%v", got, err)
	}
	if err := rc.Close(); err != nil {
		t.Fatalf("close limitReadCloser: %v", err)
	}
	if _, statErr := rawFile.Stat(); !errors.Is(statErr, os.ErrClosed) {
		t.Fatalf("underlying file must be closed, stat err=%v", statErr)
	}

	// 连续执行 100 次 Range 读取并关闭，确认文件描述符数量不泄漏。
	before, hasFDDir := countOpenFDs(t)
	for i := 0; i < 100; i++ {
		stream, err := GetLocalObjectStream(objectKey, "bytes=2-5")
		if err != nil {
			t.Fatalf("range iteration %d: %v", i, err)
		}
		data, readErr := io.ReadAll(stream.Body)
		closeErr := stream.Body.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("iteration %d readErr=%v closeErr=%v", i, readErr, closeErr)
		}
		if stream.StatusCode != http.StatusPartialContent || stream.ContentLength != 4 || stream.ContentRange != "bytes 2-5/16" || string(data) != "2345" {
			t.Fatalf("iteration %d stream=%+v data=%q", i, stream, data)
		}
	}
	if hasFDDir {
		after, ok := countOpenFDs(t)
		if ok && after-before > 8 {
			t.Fatalf("FD leak detected across 100 range requests: before=%d after=%d", before, after)
		}
	}
}

func TestHeadLocalObjectRangeSemantics(t *testing.T) {
	withTempDataDir(t)
	objectKey := "head-local/sample.bin"
	if err := PutLocalObject(objectKey, []byte("0123456789")); err != nil {
		t.Fatalf("put local object: %v", err)
	}
	full, err := HeadLocalObject(objectKey, "")
	if err != nil || full.StatusCode != http.StatusOK || full.ContentLength != 10 || full.AcceptRanges != "bytes" {
		t.Fatalf("head full = %+v err=%v", full, err)
	}
	partial, err := HeadLocalObject(objectKey, "bytes=3-6")
	if err != nil || partial.StatusCode != http.StatusPartialContent || partial.ContentLength != 4 || partial.ContentRange != "bytes 3-6/10" {
		t.Fatalf("head partial = %+v err=%v", partial, err)
	}
	invalid, err := HeadLocalObject(objectKey, "bytes=99-100")
	if err != nil || invalid.StatusCode != http.StatusRequestedRangeNotSatisfiable || invalid.ContentRange != "bytes */10" {
		t.Fatalf("head invalid = %+v err=%v", invalid, err)
	}
}
