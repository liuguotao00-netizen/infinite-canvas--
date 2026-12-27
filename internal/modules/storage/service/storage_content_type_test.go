package service

import "testing"

func TestValidateStoredMediaTypeRejectsPlaylistConcatAndTextSpoofing(t *testing.T) {
	rejected := []struct {
		name     string
		declared string
		probe    []byte
	}{
		{
			name:     "EXTM3U 冒充 video/mp4",
			declared: "video/mp4",
			probe:    []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:10.0,\nhttp://169.254.169.254/latest/meta-data/\n"),
		},
		{
			name:     "带 BOM 的 EXTM3U 冒充二进制",
			declared: "application/octet-stream",
			probe:    append([]byte{0xEF, 0xBB, 0xBF}, []byte("  #extm3u\nfile:///etc/passwd\n")...),
		},
		{
			name:     "ffconcat 冒充 video/mp4",
			declared: "video/mp4",
			probe:    []byte("ffconcat version 1.0\nfile '/etc/passwd'\n"),
		},
		{
			name:     "ffconcat 冒充 audio/wav",
			declared: "audio/wav",
			probe:    []byte("\n  FFCONCAT version 1.0\nfile 'http://127.0.0.1:8080/secret'\n"),
		},
		{
			name:     "纯文本冒充 video/mp4",
			declared: "video/mp4",
			probe:    []byte("plain text pretending to be an mp4 file"),
		},
		{
			name:     "纯文本冒充 audio/mpeg",
			declared: "audio/mpeg",
			probe:    []byte("not really an mp3 audio stream"),
		},
		{
			name:     "声明 HLS 播放列表 MIME",
			declared: "application/vnd.apple.mpegurl",
			probe:    nil,
		},
		{
			name:     "声明 x-mpegurl MIME",
			declared: "audio/x-mpegurl",
			probe:    nil,
		},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validateStoredMediaType(tc.declared, tc.probe); err == nil {
				t.Fatalf("expected %s to be rejected", tc.name)
			}
		})
	}

	// 合法 MP4 二进制头与合法纯文本仍应正常放行。
	mp4Header := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00}
	if mime, err := validateStoredMediaType("video/mp4", mp4Header); err != nil || mime != "video/mp4" {
		t.Fatalf("valid mp4 rejected: mime=%q err=%v", mime, err)
	}
	wavHeader := []byte{'R', 'I', 'F', 'F', 0x24, 0x00, 0x00, 0x00, 'W', 'A', 'V', 'E', 'f', 'm', 't', ' '}
	if mime, err := validateStoredMediaType("audio/wav", wavHeader); err != nil || mime != "audio/wav" {
		t.Fatalf("valid wav rejected: mime=%q err=%v", mime, err)
	}
	if mime, err := validateStoredMediaType("text/plain", []byte("hello world")); err != nil || mime != "text/plain" {
		t.Fatalf("valid text/plain rejected: mime=%q err=%v", mime, err)
	}
}
