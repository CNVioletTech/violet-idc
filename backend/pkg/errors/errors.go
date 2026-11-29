package errors

import (
	stderrors "errors"
	"fmt"
)

// AppError 结构化业务错误
type AppError struct {
	Code    int    // 业务错误码 (对应 pkg/code 中的常量)
	Message string // 可选的自定义消息 (覆盖 i18n 默认)
	Err     error  // 包装的底层错误
}

// Error 实现 error 接口
func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("code=%d: %s: %v", e.Code, e.Message, e.Err)
	}
	if e.Message != "" {
		return fmt.Sprintf("code=%d: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("code=%d", e.Code)
}

// Unwrap 支持 errors.Is / errors.As
func (e *AppError) Unwrap() error {
	return e.Err
}

// New 创建新的业务错误
func New(code int) *AppError {
	return &AppError{Code: code}
}

// Newf 创建带消息的业务错误
func Newf(code int, format string, args ...any) *AppError {
	return &AppError{
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	}
}

// Wrap 包装底层错误为业务错误
func Wrap(code int, err error) *AppError {
	if err == nil {
		return nil
	}
	return &AppError{
		Code: code,
		Err:  err,
	}
}

// Wrapf 包装底层错误并附加消息
func Wrapf(code int, err error, format string, args ...any) *AppError {
	if err == nil {
		return nil
	}
	return &AppError{
		Code:    code,
		Message: fmt.Sprintf(format, args...),
		Err:     err,
	}
}

// CodeOf 提取错误中的业务错误码，非 AppError 返回 fallback
func CodeOf(err error, fallback int) int {
	if err == nil {
		return fallback
	}
	var appErr *AppError
	if As(err, &appErr) {
		return appErr.Code
	}
	return fallback
}

// Is 委托标准库
func Is(err, target error) bool {
	return stderrors.Is(err, target)
}

// As 委托标准库
func As(err error, target any) bool {
	return stderrors.As(err, target)
}
