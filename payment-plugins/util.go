package paymentplugins

import (
	"fmt"
	"math"
	"strings"
)

// formatFen 将整数分格式化为 yuan 字符串（两位小数），全程整数运算，拒绝负数与溢出。
func formatFen(fen int64) (string, error) {
	if fen < 0 {
		return "", fmt.Errorf("amount must not be negative")
	}
	yuan := fen / 100
	cents := fen % 100
	return fmt.Sprintf("%d.%02d", yuan, cents), nil
}

// parseYuanToFen 严格解析非负 yuan 金额为整数分：只接受整数或 1-2 位小数，拒绝非法字符与溢出。
func parseYuanToFen(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("empty amount")
	}
	if strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		return 0, fmt.Errorf("invalid amount sign")
	}
	integerPart := value
	fractionPart := ""
	if dot := strings.IndexByte(value, '.'); dot >= 0 {
		if strings.Count(value, ".") != 1 {
			return 0, fmt.Errorf("invalid amount format")
		}
		integerPart = value[:dot]
		fractionPart = value[dot+1:]
		if len(fractionPart) == 0 || len(fractionPart) > 2 {
			return 0, fmt.Errorf("invalid amount fraction")
		}
	}
	if integerPart == "" {
		return 0, fmt.Errorf("invalid amount integer")
	}
	for _, char := range integerPart {
		if char < '0' || char > '9' {
			return 0, fmt.Errorf("invalid amount digits")
		}
	}
	for _, char := range fractionPart {
		if char < '0' || char > '9' {
			return 0, fmt.Errorf("invalid amount fraction")
		}
	}
	yuan, err := parseNonNegativeInt64(integerPart)
	if err != nil {
		return 0, err
	}
	var cents int64
	switch len(fractionPart) {
	case 0:
		cents = 0
	case 1:
		cents = int64(fractionPart[0]-'0') * 10
	case 2:
		cents = int64(fractionPart[0]-'0')*10 + int64(fractionPart[1]-'0')
	}
	if yuan > (math.MaxInt64-cents)/100 {
		return 0, fmt.Errorf("amount overflow")
	}
	return yuan*100 + cents, nil
}

func parseNonNegativeInt64(digits string) (int64, error) {
	var value int64
	for _, char := range digits {
		digit := int64(char - '0')
		if value > (math.MaxInt64-digit)/10 {
			return 0, fmt.Errorf("amount overflow")
		}
		value = value*10 + digit
	}
	return value, nil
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
