package paymentplugins

import (
	"fmt"
	"strconv"
	"strings"
)

func formatFen(fen int64) string {
	return fmt.Sprintf("%.2f", float64(fen)/100)
}

func parseYuanToFen(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("empty amount")
	}
	parts := strings.SplitN(value, ".", 2)
	yuan, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, err
	}
	fen := yuan * 100
	if len(parts) == 1 {
		return fen, nil
	}
	frac := parts[1] + "00"
	if len(frac) > 2 {
		frac = frac[:2]
	}
	cents, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, err
	}
	return fen + cents, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func truncateUTF8(value string, limit int) string {
	value = strings.TrimSpace(value)
	for len([]byte(value)) > limit {
		runes := []rune(value)
		value = string(runes[:len(runes)-1])
	}
	return value
}
