package service

import (
	"encoding/binary"
	"testing"
)

func TestCodecFromMoovDetectsHEVC(t *testing.T) {
	stsd := make([]byte, 16)
	copy(stsd[12:16], "hvc1")
	moov := box("trak", box("mdia", box("minf", box("stbl", box("stsd", stsd)))))
	if got := codecFromMoov(moov); got != VideoCodecH265 {
		t.Fatalf("codec = %q, want %s", got, VideoCodecH265)
	}
}

func box(typ string, payload []byte) []byte {
	buf := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(buf)))
	copy(buf[4:8], typ)
	copy(buf[8:], payload)
	return buf
}
