package firewall

import "context"

type requestAppsKey struct{}

// WithApps 把「这次请求涉及哪些应用」的解析函数放进上下文。解析要看路径、令牌与请求体，
// 只有命中地理规则、需要判应用级风控开关时才会调用。
func WithApps(ctx context.Context, resolve func() []int64) context.Context {
	return context.WithValue(ctx, requestAppsKey{}, resolve)
}

// AppsFrom 这次请求涉及的应用；认不出来时为空。
func AppsFrom(ctx context.Context) []int64 {
	resolve, ok := ctx.Value(requestAppsKey{}).(func() []int64)
	if !ok || resolve == nil {
		return nil
	}
	return resolve()
}
