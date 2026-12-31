package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/identity"
)

type outputOpts struct {
	JSON  bool
	Quiet bool
}

// extractGlobalFlags 允许 --json / -q / --quiet 出现在任意参数位置（除非在 -- 之后）。
func extractGlobalFlags(args []string) (outputOpts, []string) {
	var opts outputOpts
	rest := make([]string, 0, len(args))
	stopParsing := false
	for _, a := range args {
		if stopParsing {
			rest = append(rest, a)
			continue
		}
		switch a {
		case "--":
			stopParsing = true
			rest = append(rest, a)
		case "--json":
			opts.JSON = true
		case "-q", "--quiet":
			opts.Quiet = true
		default:
			rest = append(rest, a)
		}
	}
	return opts, rest
}

func printJSON(v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := os.Stdout.Write(buf.Bytes())
	return err
}

func printRawJSON(raw json.RawMessage) error {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		fmt.Println(string(raw))
		return nil
	}
	out.WriteByte('\n')
	_, err := os.Stdout.Write(out.Bytes())
	return err
}

func newTabWriter() *tabwriter.Writer {
	return tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
}

func newCloudClient() (*identity.Store, *cloudapi.Client, error) {
	store, err := openStore()
	if err != nil {
		return nil, nil, err
	}
	return store, cloudapi.New(store), nil
}

func readContentSource(inline, filePath string) (string, error) {
	if strings.TrimSpace(filePath) != "" {
		if strings.TrimSpace(filePath) == "-" {
			raw, err := io.ReadAll(io.LimitReader(os.Stdin, 2<<20))
			if err != nil {
				return "", err
			}
			return string(raw), nil
		}
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	if strings.TrimSpace(inline) == "-" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 2<<20))
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	return inline, nil
}

func parseJSONObjectSource(inline, filePath string) (map[string]any, error) {
	src, err := readContentSource(inline, filePath)
	if err != nil {
		return nil, err
	}
	src = strings.TrimSpace(src)
	if src == "" {
		return map[string]any{}, nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(src), &obj); err != nil {
		return nil, badArgs("解析 JSON 参数对象失败: %v", err)
	}
	if obj == nil {
		obj = map[string]any{}
	}
	return obj, nil
}

func strFromMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok && v != nil {
		switch s := v.(type) {
		case string:
			return s
		case float64:
			if s == float64(int64(s)) {
				return fmt.Sprintf("%d", int64(s))
			}
			return fmt.Sprintf("%.2f", s)
		default:
			return fmt.Sprintf("%v", v)
		}
	}
	return ""
}

func truncateDisplay(s string, maxRunes int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func badArgs(format string, args ...any) error {
	return &cloudapi.APIError{
		StatusCode: 400,
		Reason:     "INVALID_ARGS",
		Message:    fmt.Sprintf(format, args...),
	}
}
