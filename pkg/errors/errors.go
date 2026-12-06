package errors

type AppError struct {
	Code       int
	HTTPStatus int
	Message    string
	// Data 随错误一起返回给调用方的结构化信息（响应信封的 data），例如封禁详情与申诉凭证；可为空
	Data any
	// Public 表示 Message 是写给终端用户的正式文案。响应层对 429 与 5xx 默认改写成按状态码的通用提示，
	// 标了 Public 的错误原样保留，例如「登录失败次数过多，请 15 分钟后重试」「短信服务暂时不可用」。
	Public bool
}

func (e *AppError) Error() string {
	return e.Message
}

func New(code int, httpStatus int, message string) *AppError {
	return &AppError{Code: code, HTTPStatus: httpStatus, Message: message}
}

// NewPublic 同 New，消息标为正式文案：响应层不再按状态码改写（见 AppError.Public）。
func NewPublic(code int, httpStatus int, message string) *AppError {
	return &AppError{Code: code, HTTPStatus: httpStatus, Message: message, Public: true}
}

// WithData 带上结构化信息（响应信封的 data）
func (e *AppError) WithData(data any) *AppError {
	e.Data = data
	return e
}
