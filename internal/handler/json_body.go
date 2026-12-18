package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const defaultJSONBodyLimit = 1 << 20

var errJSONBodyTooLarge = errors.New("请求体过大")

func decodeJSONBody(r *http.Request, dst any, optional bool) error {
	if r == nil || r.Body == nil {
		if optional {
			return nil
		}
		return io.EOF
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, defaultJSONBodyLimit+1))
	if err != nil {
		return err
	}
	if len(body) > defaultJSONBodyLimit {
		return errJSONBodyTooLarge
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		if optional {
			return nil
		}
		return io.EOF
	}
	return json.Unmarshal(trimmed, dst)
}
