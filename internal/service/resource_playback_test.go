package service

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
)

func TestCodecFromMoovDetectsHEVC(t *testing.T) {
	stsd := make([]byte, 16)
	copy(stsd[12:16], "hvc1")
	moov := box("trak", box("mdia", box("minf", box("stbl", box("stsd", stsd)))))
	if got := codecFromMoov(moov); got != videoCodecH265 {
		t.Fatalf("codec = %q, want %s", got, videoCodecH265)
	}
}

func TestOpenResourceFilePlaybackFallsBackAndSkipsResourceSize(t *testing.T) {
	dir := t.TempDir()
	prevDriver, prevDSN := config.Cfg.StorageDriver, config.Cfg.DatabaseDSN
	t.Cleanup(func() {
		config.Cfg.StorageDriver = prevDriver
		config.Cfg.DatabaseDSN = prevDSN
	})
	config.Cfg.StorageDriver = "sqlite"
	config.Cfg.DatabaseDSN = filepath.Join(dir, "app.db")

	key := "users/u/video/clip.mp4"
	if err := putLocalObject(key, []byte("original-bytes")); err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{
		ID: "res-1", Provider: "local", Status: model.ResourceStatusReady,
		ObjectKey: key, MimeType: "video/mp4", Size: int64(len("original-bytes")),
		PlaybackStatus: model.PlaybackStatusProcessing,
	}
	stream, err := OpenResourceFile(resource, "playback", "")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "original-bytes" {
		t.Fatalf("fallback body = %q", body)
	}
	if resource.Size != int64(len("original-bytes")) {
		t.Fatalf("resource size changed to %d", resource.Size)
	}

	playback := []byte("h264-playback-bytes")
	path, err := playbackFilePath(resource.ID + ".mp4")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, playback, 0o644); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(path, localStorageDataDir()+string(filepath.Separator)) {
		t.Fatalf("playback path %s is inside resource dir %s", path, localStorageDataDir())
	}
	resource.PlaybackStatus = model.PlaybackStatusReady
	resource.PlaybackObjectKey = resource.ID + ".mp4"
	stream, err = OpenResourceFile(resource, "playback", "")
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(playback) {
		t.Fatalf("playback body = %q", body)
	}
	if stream.MimeType != "video/mp4" || stream.ContentLength != int64(len(playback)) {
		t.Fatalf("stream mime=%q length=%d", stream.MimeType, stream.ContentLength)
	}
	if resource.Size == int64(len(playback)) {
		t.Fatal("playback length must not replace resource size")
	}
}

func box(typ string, payload []byte) []byte {
	buf := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(buf)))
	copy(buf[4:8], typ)
	copy(buf[8:], payload)
	return buf
}
