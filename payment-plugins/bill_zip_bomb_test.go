package paymentplugins

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// L-A2：验证多文件 ZIP 总解压字节超过 maxTradeBillBytes（32 MiB）时被拦截，
// 且伪造 UncompressedSize 绕过前置检查的 ZIP Bomb 同样在解压阶段被立即拒绝。
func TestAlipayBillZipBombCumulativeActualBytesBlocked(t *testing.T) {
	buildZip := func() []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		chunk := bytes.Repeat([]byte("A"), 12<<20)
		for _, name := range []string{"bill_1.csv", "bill_2.csv", "bill_3.csv"} {
			fw, err := zw.Create(name)
			if err != nil {
				t.Fatalf("create zip entry %s: %v", name, err)
			}
			if _, err := fw.Write(chunk); err != nil {
				t.Fatalf("write zip entry %s: %v", name, err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatalf("close zip: %v", err)
		}
		return buf.Bytes()
	}

	// 场景 1：单文件 < 32 MiB，但 3 个 CSV 累计 36 MiB > maxTradeBillBytes，必须拦截。
	t.Run("cumulative_exceeds_limit", func(t *testing.T) {
		raw := buildZip()
		files, err := alipayBillFiles(raw)
		if err == nil || len(files) != 0 {
			t.Fatalf("expected error, got files=%d err=%v", len(files), err)
		}
		if !strings.Contains(err.Error(), "超过安全限制") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	// 场景 2：篡改第三个条目中央目录 UncompressedSize=100 试图绕过前置元数据检查，
	// 必须在解压循环内被拒绝（超过安全限制或 zip.ErrFormat），绝不落入内存。
	t.Run("forged_uncompressed_size_blocked", func(t *testing.T) {
		raw := buildZip()
		cdSig := []byte{0x50, 0x4b, 0x01, 0x02}
		patched := false
		for offset := 0; offset < len(raw)-46; {
			idx := bytes.Index(raw[offset:], cdSig)
			if idx < 0 {
				break
			}
			pos := offset + idx
			nameLen := int(binary.LittleEndian.Uint16(raw[pos+28 : pos+30]))
			if pos+46+nameLen <= len(raw) && string(raw[pos+46:pos+46+nameLen]) == "bill_3.csv" {
				binary.LittleEndian.PutUint32(raw[pos+24:pos+28], 100)
				patched = true
				break
			}
			offset = pos + 4
		}
		if !patched {
			t.Fatal("failed to locate bill_3.csv central directory header")
		}
		files, err := alipayBillFiles(raw)
		if err == nil || len(files) != 0 {
			t.Fatalf("expected forged ZIP bomb to be rejected, got files=%d err=%v", len(files), err)
		}
		if !strings.Contains(err.Error(), "超过安全限制") && !errors.Is(err, zip.ErrFormat) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
