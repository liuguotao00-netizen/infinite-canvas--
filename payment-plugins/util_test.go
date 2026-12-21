package paymentplugins

import (
	"math"
	"testing"
)

func TestFormatFenUsesIntegerArithmetic(t *testing.T) {
	cases := map[int64]string{
		0: "0.00", 1: "0.01", 10: "0.10", 100: "1.00", 12345: "123.45",
		math.MaxInt64: "92233720368547758.07",
	}
	for fen, want := range cases {
		got, err := formatFen(fen)
		if err != nil || got != want {
			t.Fatalf("formatFen(%d) = %q, %v; want %q", fen, got, err, want)
		}
	}
	if _, err := formatFen(-1); err == nil {
		t.Fatal("negative fen must be rejected")
	}
}

func TestParseYuanToFenStrictAndOverflowSafe(t *testing.T) {
	valid := map[string]int64{
		"0": 0, "0.00": 0, "0.01": 1, "0.1": 10, "1.2": 120, "1.23": 123, "123.45": 12345,
		"92233720368547758.07": math.MaxInt64,
	}
	for input, want := range valid {
		got, err := parseYuanToFen(input)
		if err != nil || got != want {
			t.Fatalf("parseYuanToFen(%q) = %d, %v; want %d", input, got, err, want)
		}
	}
	for _, input := range []string{"", " ", "abc", "-1", "+1", "1.", ".5", "1.234", "1e3", "1,00", "1.2.3", "92233720368547758.08", "999999999999999999999"} {
		if _, err := parseYuanToFen(input); err == nil {
			t.Fatalf("parseYuanToFen(%q) should fail", input)
		}
	}
}
