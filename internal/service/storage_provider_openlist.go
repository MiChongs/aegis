package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	neturl "net/url"
	"path"
	"strconv"
	"strings"
	"time"

	storagedomain "aegis/internal/domain/storage"
)

// OpenList / AList v3：https://doc.oplist.org/
//
// 对方已经把各家网盘抹平成路径，这里只调它的接口：写入走流式上传，读取要 raw_url ——
// 不需要代理的网盘给的就是网盘自己的真实链接，必须代理的给 OpenList 的 /p/ 地址。

const (
	openListCodeOK           = 200
	openListCodeUnauthorized = 401
	openListSessionTTL       = 24 * time.Hour
	openListLinkTTL          = 10 * time.Minute
)

type openListProvider struct {
	httpClient  *http.Client
	credentials *storageCredentials
}

func newOpenListProvider(httpClient *http.Client, credentials *storageCredentials) storageProvider {
	return &openListProvider{httpClient: httpClient, credentials: credentials}
}

func (p *openListProvider) Name() string { return storagedomain.ProviderOpenList }

type openListReply struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func parseOpenList(resp *driveHTTPResponse, op string, out any) error {
	var reply openListReply
	if err := json.Unmarshal(resp.Body, &reply); err != nil || reply.Code == 0 {
		return &driveAPIError{Provider: "OpenList ", Op: op, Status: resp.Status, Message: "响应无法解析，请检查站点地址"}
	}
	if reply.Code != openListCodeOK {
		// 对象不存在与其他内部错误共用 500，只能看消息。
		if strings.Contains(strings.ToLower(reply.Message), "object not found") {
			return errDriveObjectMissing()
		}
		return &driveAPIError{Provider: "OpenList ", Op: op, Status: resp.Status, Code: strconv.Itoa(reply.Code), Message: reply.Message}
	}
	if out != nil && len(reply.Data) > 0 {
		if err := json.Unmarshal(reply.Data, out); err != nil {
			return &driveAPIError{Provider: "OpenList ", Op: op, Status: resp.Status, Message: "响应内容无法解析"}
		}
	}
	return nil
}

func openListBase(raw *storagedomain.OpenListConfig) string {
	return strings.TrimRight(strings.TrimSpace(raw.Endpoint), "/") + "/api"
}

func openListPath(raw *storagedomain.OpenListConfig, objectKey string) string {
	return path.Join("/", raw.MountPath, strings.TrimSpace(objectKey))
}

func (p *openListProvider) token(ctx context.Context, cfg *storagedomain.Config, raw *storagedomain.OpenListConfig, stale string) (string, error) {
	if raw.Token != "" {
		return raw.Token, nil
	}
	return p.credentials.Token(ctx, cfg, "password", stale, func(ctx context.Context, cfg *storagedomain.Config, secret string) (*driveSession, error) {
		current, err := decodeOpenListConfig(cfg.ConfigData)
		if err != nil {
			return nil, err
		}
		resp, err := driveDoJSON(ctx, p.httpClient, http.MethodPost, openListBase(current)+"/auth/login", nil,
			map[string]any{"username": current.Username, "password": secret})
		if err != nil {
			return nil, err
		}
		var data struct {
			Token string `json:"token"`
		}
		if err := parseOpenList(resp, "登录", &data); err != nil {
			return nil, err
		}
		if data.Token == "" {
			return nil, &driveAPIError{Provider: "OpenList ", Op: "登录", Message: "没有返回令牌"}
		}
		return &driveSession{Access: data.Token, ExpiresAt: time.Now().Add(openListSessionTTL)}, nil
	})
}

// do 带令牌发请求；账号密码登录的令牌失效时重新登录再发一次。
func (p *openListProvider) do(ctx context.Context, cfg *storagedomain.Config, op string, out any,
	send func(base, token string) (*driveHTTPResponse, error)) error {
	raw, err := decodeOpenListConfig(cfg.ConfigData)
	if err != nil {
		return err
	}
	stale := ""
	for {
		token, err := p.token(ctx, cfg, raw, stale)
		if err != nil {
			return err
		}
		resp, err := send(openListBase(raw), token)
		if err != nil {
			return err
		}
		err = parseOpenList(resp, op, out)
		apiErr, ok := errors.AsType[*driveAPIError](err)
		if !ok || apiErr.Code != strconv.Itoa(openListCodeUnauthorized) || raw.Token != "" || stale != "" {
			return err
		}
		stale = token
	}
}

func (p *openListProvider) post(ctx context.Context, cfg *storagedomain.Config, op, action string, payload, out any, headers map[string]string) error {
	return p.do(ctx, cfg, op, out, func(base, token string) (*driveHTTPResponse, error) {
		merged := map[string]string{"Authorization": token}
		for key, value := range headers {
			merged[key] = value
		}
		return driveDoJSON(ctx, p.httpClient, http.MethodPost, base+action, merged, payload)
	})
}

type openListObject struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	IsDir    bool      `json:"is_dir"`
	Modified time.Time `json:"modified"`
	RawURL   string    `json:"raw_url"`
	Provider string    `json:"provider"`
}

func (p *openListProvider) get(ctx context.Context, cfg *storagedomain.Config, fullPath, password string, headers map[string]string) (*openListObject, error) {
	var object openListObject
	if err := p.post(ctx, cfg, "读取文件信息", "/fs/get", map[string]any{"path": fullPath, "password": password}, &object, headers); err != nil {
		return nil, err
	}
	return &object, nil
}

func (p *openListProvider) HealthCheck(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error) {
	raw, err := decodeOpenListConfig(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	folder := openListPath(raw, "")
	object, err := p.get(ctx, cfg, folder, raw.PathPassword, nil)
	created := false
	if isStorageObjectNotFound(err) {
		if err := p.post(ctx, cfg, "新建目录", "/fs/mkdir", map[string]any{"path": folder}, nil, nil); err != nil {
			return nil, err
		}
		created = true
		object, err = p.get(ctx, cfg, folder, raw.PathPassword, nil)
	}
	if err != nil {
		return nil, err
	}
	if !object.IsDir {
		return nil, &driveAPIError{Provider: "OpenList ", Op: "检查写入目录", Message: folder + " 是一个文件"}
	}
	return map[string]any{"path": folder, "driver": object.Provider, "folderCreated": created}, nil
}

func (p *openListProvider) Upload(ctx context.Context, cfg *storagedomain.Config, input storagedomain.UploadInput) (*storagedomain.StoredObject, error) {
	raw, err := decodeOpenListConfig(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	content, err := newDriveContent(input.Content, input.ContentLength)
	if err != nil {
		return nil, err
	}
	defer content.cleanup()
	fullPath := openListPath(raw, input.ObjectKey)
	err = p.do(ctx, cfg, "上传", nil, func(base, token string) (*driveHTTPResponse, error) {
		section, err := content.Section(0, content.size)
		if err != nil {
			return nil, err
		}
		defer closeSilently(section)
		return driveDo(ctx, p.httpClient, driveHTTPRequest{Method: http.MethodPut, URL: base + "/fs/put", Body: section, Length: content.size, Headers: map[string]string{
			"Authorization": token,
			"File-Path":     neturl.PathEscape(fullPath),
			"Password":      raw.PathPassword,
			"Overwrite":     "true",
			"Content-Type":  firstNonEmpty(input.ContentType, "application/octet-stream"),
			"X-File-Size":   strconv.FormatInt(content.size, 10),
			"X-File-Md5":    content.MD5,
			"X-File-Sha256": content.SHA256,
		}})
	})
	if err != nil {
		return nil, err
	}
	return &storagedomain.StoredObject{
		Bucket: raw.Endpoint, Key: input.ObjectKey, FileName: input.FileName, Size: content.size, ContentType: input.ContentType, ETag: content.MD5,
	}, nil
}

func (p *openListProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, options directLinkOptions) (*storagedomain.DirectLink, error) {
	raw, err := decodeOpenListConfig(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	// 部分网盘的链接与 IP、User-Agent 绑定，把访问者的信息转给 OpenList 去解析。
	object, err := p.get(ctx, cfg, openListPath(raw, objectKey), raw.PathPassword, map[string]string{
		"User-Agent": options.UserAgent, "X-Forwarded-For": options.ClientIP, "X-Real-Ip": options.ClientIP,
	})
	if err != nil {
		return nil, err
	}
	if object.IsDir {
		return nil, errDriveObjectMissing()
	}
	if object.RawURL == "" {
		return nil, &driveAPIError{Provider: "OpenList ", Op: "获取下载链接", Message: "没有返回下载地址"}
	}
	return &storagedomain.DirectLink{URL: object.RawURL, ExpiresAt: time.Now().Add(openListLinkTTL), PerClient: true}, nil
}

func (p *openListProvider) Open(ctx context.Context, cfg *storagedomain.Config, objectKey string) (*storagedomain.ObjectReader, error) {
	options := directLinkOptions{UserAgent: "Aegis-Storage"}
	link, err := p.DirectLink(ctx, cfg, objectKey, options)
	if err != nil {
		return nil, err
	}
	resp, err := openDirectLink(ctx, p.httpClient, "OpenList ", link.URL, map[string]string{"User-Agent": options.UserAgent})
	if err != nil {
		return nil, err
	}
	return driveObjectReader(resp, objectKey), nil
}

func (p *openListProvider) PublicURL(context.Context, *storagedomain.Config, string, time.Duration) (string, error) {
	return "", errors.New("OpenList 没有公开文件地址")
}

func (p *openListProvider) Delete(ctx context.Context, cfg *storagedomain.Config, objectKey string) error {
	raw, err := decodeOpenListConfig(cfg.ConfigData)
	if err != nil {
		return err
	}
	dir, name := path.Split(openListPath(raw, objectKey))
	err = p.post(ctx, cfg, "删除文件", "/fs/remove", map[string]any{"dir": path.Clean(dir), "names": []string{name}}, nil, nil)
	if isStorageObjectNotFound(err) {
		return nil
	}
	return err
}
