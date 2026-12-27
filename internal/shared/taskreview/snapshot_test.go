package taskreview

import (
	"testing"
	"time"
)

func TestUTCTimestampScanNormalizesTimeZones(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*3600)
	baseUTC := time.Date(2026, 6, 1, 2, 15, 30, 500_000_000, time.UTC)
	want := "2026-06-01T02:15:30Z"

	cases := []struct {
		name string
		src  any
		want string
	}{
		{name: "time.Time in UTC+8", src: baseUTC.In(shanghai), want: want},
		{name: "time.Time in UTC", src: baseUTC, want: want},
		{name: "RFC3339 string with +08:00", src: "2026-06-01T10:15:30+08:00", want: want},
		{name: "PG text timestamp with offset", src: []byte("2026-06-01 10:15:30.5+08"), want: want},
		{name: "nil", src: nil, want: ""},
		{name: "zero time", src: time.Time{}, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ts UTCTimestamp
			if err := ts.Scan(tc.src); err != nil {
				t.Fatalf("Scan(%T) err=%v", tc.src, err)
			}
			if string(ts) != tc.want || ts.String() != tc.want {
				t.Fatalf("got %q (String=%q), want %q", string(ts), ts.String(), tc.want)
			}
		})
	}
}
