package canvas

import (
	"errors"
	"testing"
)

func TestResolveCanvasVideoSource(t *testing.T) {
	cases := []struct {
		name       string
		storageKey string
		content    string
		want       string
		wantErr    error
	}{
		{name: "storageKey only resource", storageKey: "resource:res-1", want: "/api/resources/res-1/file"},
		{name: "storageKey wins over external content", storageKey: "resource:res-1", content: "https://cdn.example/v.mp4", want: "/api/resources/res-1/file"},
		{name: "resource key in content", content: "resource:res-2", want: "/api/resources/res-2/file"},
		{name: "content resource file URL", content: "/api/resources/res-3/file?v=1", want: "/api/resources/res-3/file?v=1"},
		{name: "non-resource storageKey falls back to content", storageKey: "sk-legacy", content: "https://cdn.example/v.mp4", want: "https://cdn.example/v.mp4"},
		{name: "temporary blob preview rejected", content: "blob:temporary-preview", wantErr: ErrCanvasVideoSourceUnavailable},
		{name: "temporary data preview rejected", content: "data:video/mp4;base64,AAAA", wantErr: ErrCanvasVideoSourceUnavailable},
		{name: "empty source rejected", wantErr: ErrCanvasVideoInvalidSource},
		{name: "unknown source rejected", storageKey: "sk-only", wantErr: ErrCanvasVideoInvalidSource},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveCanvasVideoSource(tc.storageKey, tc.content)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err=%v want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got=%q err=%v want %q", got, err, tc.want)
			}
		})
	}
}
