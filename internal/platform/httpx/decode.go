package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"

	"mfncanvas/internal/platform/kernel"
)

// DefaultMaxBodyBytes 是普通 JSON 请求体的默认上限（1 MiB）；大请求路由需显式使用 DecodeJSONWithLimit。
const DefaultMaxBodyBytes int64 = 1 << 20

// defaultDTOValidator 是并发安全的只读结构体校验器单例，避免每请求重复创建与反射解析。
var defaultDTOValidator = validator.New()

// DecodeJSON 以默认 1 MiB 上限严格解码 JSON：拒绝未知字段，并在解码后校验 validator 标签。
// 失败时直接写出统一错误信封并返回错误，调用方只需 return。
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return DecodeJSONWithLimit(w, r, dst, DefaultMaxBodyBytes)
}

// DecodeJSONWithLimit 允许画布批量写入等大请求显式指定 body 上限。
func DecodeJSONWithLimit(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	if err := ensureDecodable(dst); err != nil {
		appErr := kernel.BadRequest("请求参数无效")
		appErr.Reason = kernel.ReasonInvalidArgument
		FailError(w, appErr)
		return appErr
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBodyBytes
	}
	if r == nil || r.Body == nil {
		err := kernel.BadRequest("请求体不能为空")
		FailError(w, err)
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, context.Canceled) || isNetworkClientAbort(err) {
			FailError(w, err)
			return err
		}
		appErr := decodeError(err, maxBytes)
		FailError(w, appErr)
		return appErr
	}
	// 拒绝 body 末尾拼接的第二个 JSON 值，避免解析歧义。
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		appErr := kernel.BadRequest("请求体只能包含单个 JSON 对象")
		FailError(w, appErr)
		return appErr
	}
	if err := ValidateDTO(dst); err != nil {
		FailError(w, err)
		return err
	}
	return nil
}

// DecodeOptionalJSON 允许空 body 的 POST/PATCH：空 body 时保持 dst 零值，否则按严格规则解码。
func DecodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r == nil || r.Body == nil {
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, DefaultMaxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		if errors.Is(err, context.Canceled) || isNetworkClientAbort(err) {
			FailError(w, err)
			return err
		}
		appErr := decodeError(err, DefaultMaxBodyBytes)
		FailError(w, appErr)
		return appErr
	}
	// 与 DecodeJSON 一致：拒绝 body 末尾拼接的第二个 JSON 值。
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		appErr := kernel.BadRequest("请求体只能包含单个 JSON 对象")
		appErr.Reason = kernel.ReasonInvalidArgument
		FailError(w, appErr)
		return appErr
	}
	if err := ValidateDTO(dst); err != nil {
		FailError(w, err)
		return err
	}
	return nil
}

// ValidateDTO 对 DTO 执行 validator 校验并把字段名转成稳定可读的错误消息。
// 批量接口常以 *[]DTO 作为解码目标：切片/数组本身不是结构体，必须逐元素校验，不能直接交给 validator 判为无效。
func ValidateDTO(dst any) error {
	if dst == nil {
		return nil
	}
	value := reflect.ValueOf(dst)
	for value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
		for index := 0; index < value.Len(); index++ {
			item := value.Index(index)
			if item.Kind() == reflect.Ptr {
				if item.IsNil() {
					continue
				}
				item = item.Elem()
			}
			if item.Kind() != reflect.Struct {
				continue
			}
			if err := validateStructDTO(item.Interface()); err != nil {
				return err
			}
		}
		return nil
	}
	if value.Kind() != reflect.Struct {
		return nil
	}
	return validateStructDTO(dst)
}

func validateStructDTO(dst any) error {
	err := defaultDTOValidator.Struct(dst)
	if err == nil {
		return nil
	}
	var validationErrors validator.ValidationErrors
	if errors.As(err, &validationErrors) {
		messages := make([]string, 0, len(validationErrors))
		for _, fieldErr := range validationErrors {
			path := fieldPath(fieldErr)
			messages = append(messages, fmt.Sprintf("%s 校验失败(%s)", path, fieldErr.Tag()))
		}
		appErr := kernel.BadRequest(strings.Join(messages, "; "))
		appErr.Reason = kernel.ReasonInvalidArgument
		return appErr
	}
	appErr := kernel.BadRequest("请求参数无效")
	appErr.Reason = kernel.ReasonInvalidArgument
	return appErr
}

func fieldPath(fieldErr validator.FieldError) string {
	namespace := fieldErr.Namespace()
	// 去掉结构体名，保留嵌套字段路径。
	if idx := strings.Index(namespace, "."); idx >= 0 {
		namespace = namespace[idx+1:]
	}
	if namespace != "" {
		return namespace
	}
	return fieldErr.Field()
}

func decodeError(err error, maxBytes int64) *kernel.AppError {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		appErr := kernel.BadRequest(fmt.Sprintf("请求体超过大小限制(%d 字节)", maxBytes))
		appErr.Reason = kernel.ReasonInvalidArgument
		return appErr
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		appErr := kernel.BadRequest(fmt.Sprintf("字段 %s 类型错误", typeErr.Field))
		appErr.Reason = kernel.ReasonInvalidArgument
		return appErr
	}
	message := "请求体 JSON 格式无效"
	if strings.Contains(err.Error(), "unknown field") {
		message = "请求体包含未知字段"
	}
	if errors.Is(err, io.EOF) {
		message = "请求体不能为空"
	}
	appErr := kernel.BadRequest(message)
	appErr.Reason = kernel.ReasonInvalidArgument
	return appErr
}

// 编译期确认 dst 必须是可写入的指针，避免传入非指针在运行时才 panic。
func ensureDecodable(dst any) error {
	value := reflect.ValueOf(dst)
	if value.Kind() != reflect.Ptr || value.IsNil() {
		return errors.New("解码目标必须是非空指针")
	}
	return nil
}
