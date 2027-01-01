package aigateway

import "time"

// ResponseOwner 用户密钥、登录会话与应用函数密钥各自拥有独立的响应空间。
type ResponseOwner struct {
	AppID, UserID, CredentialID int64
}

type ResponseRoute struct {
	ResponseOwner
	ID                           string
	ConfigID                     int64
	Model, Upstream, RequestNo   string
	InputEstimate, ContextTokens int64
	OutputIDs                    []string
	Pending                      bool
	CreatedAt                    time.Time
}
