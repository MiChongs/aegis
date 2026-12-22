package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	storagedomain "aegis/internal/domain/storage"
	"github.com/golang-jwt/jwt/v5"
)

// 阿里云盘开放平台：https://www.yuque.com/aliyundrive/zpfszx

const (
	alipanBaseURL     = "https://openapi.alipan.com"
	alipanLinkSeconds = 14400
	alipanPartSize    = int64(20 << 20)
	alipanMaxParts    = 10000
	// 上传地址一小时有效，提前换新。
	alipanUploadURLTTL = 50 * time.Minute
)

type alipanDriver struct {
	httpClient  *http.Client
	credentials *storageCredentials
	baseURL     string
	drives      sync.Map // 账号 + 空间 → drive_id
}

func newAlipanDriver(httpClient *http.Client, credentials *storageCredentials) *alipanDriver {
	return &alipanDriver{httpClient: httpClient, credentials: credentials, baseURL: alipanBaseURL}
}

func (d *alipanDriver) name() string { return storagedomain.ProviderAlipan }

func (d *alipanDriver) root(cfg *storagedomain.Config) (string, error) {
	raw, err := decodeAlipanConfig(cfg.ConfigData)
	if err != nil {
		return "", err
	}
	return firstNonEmpty(raw.RootFolderID, "root"), nil
}

func (d *alipanDriver) account(cfg *storagedomain.Config) (string, error) {
	raw, err := decodeAlipanConfig(cfg.ConfigData)
	if err != nil {
		return "", err
	}
	return strings.Join([]string{raw.ClientID, jwtSubject(raw.RefreshToken), raw.DriveType, raw.RootFolderID}, "\x00"), nil
}

// jwtSubject 取令牌里的用户标识，只用来区分账号，不作为可信信息。
func jwtSubject(token string) string {
	claims := jwt.RegisteredClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(token, &claims); err != nil {
		return ""
	}
	return claims.Subject
}

func parseAlipan(resp *driveHTTPResponse, op string, out any) error {
	if resp.Status >= http.StatusBadRequest {
		var detail struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(resp.Body, &detail)
		return &driveAPIError{Provider: "阿里云盘", Op: op, Status: resp.Status, Code: detail.Code, Message: detail.Message}
	}
	if out == nil || len(resp.Body) == 0 {
		return nil
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return &driveAPIError{Provider: "阿里云盘", Op: op, Status: resp.Status, Message: "响应无法解析"}
	}
	return nil
}

func (d *alipanDriver) token(ctx context.Context, cfg *storagedomain.Config, stale string) (string, error) {
	return d.credentials.Token(ctx, cfg, "refresh_token", stale, func(ctx context.Context, cfg *storagedomain.Config, secret string) (*driveSession, error) {
		raw, err := decodeAlipanConfig(cfg.ConfigData)
		if err != nil {
			return nil, err
		}
		resp, err := driveDoJSON(ctx, d.httpClient, http.MethodPost, d.baseURL+"/oauth/access_token", nil, map[string]any{
			"client_id": raw.ClientID, "client_secret": raw.ClientSecret, "grant_type": "refresh_token", "refresh_token": secret,
		})
		if err != nil {
			return nil, err
		}
		var data struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			ExpiresIn    int64  `json:"expires_in"`
		}
		if err := parseAlipan(resp, "续期登录", &data); err != nil {
			return nil, err
		}
		if data.AccessToken == "" || data.RefreshToken == "" {
			return nil, &driveAPIError{Provider: "阿里云盘", Op: "续期登录", Message: "没有返回令牌"}
		}
		if before, after := jwtSubject(secret), jwtSubject(data.RefreshToken); before != "" && after != "" && before != after {
			return nil, &driveAPIError{Provider: "阿里云盘", Op: "续期登录", Message: "返回的令牌属于另一个账号"}
		}
		lifetime := time.Duration(data.ExpiresIn) * time.Second
		if lifetime <= 10*time.Minute {
			lifetime = time.Hour
		}
		return &driveSession{Access: data.AccessToken, ExpiresAt: time.Now().Add(lifetime - 5*time.Minute), NextSecret: data.RefreshToken}, nil
	})
}

func (d *alipanDriver) call(ctx context.Context, cfg *storagedomain.Config, op, path string, payload, out any) error {
	stale := ""
	for attempt := 0; ; attempt++ {
		token, err := d.token(ctx, cfg, stale)
		if err != nil {
			return err
		}
		if payload == nil {
			payload = map[string]any{}
		}
		resp, err := driveDoJSON(ctx, d.httpClient, http.MethodPost, d.baseURL+path, map[string]string{"Authorization": "Bearer " + token}, payload)
		if err != nil {
			return err
		}
		err = parseAlipan(resp, op, out)
		apiErr, ok := errors.AsType[*driveAPIError](err)
		if !ok || attempt >= 4 {
			return err
		}
		switch {
		case apiErr.Code == "AccessTokenInvalid" || apiErr.Code == "AccessTokenExpired" || apiErr.Code == "I400JD":
			if stale != "" {
				return err
			}
			stale = token
		case apiErr.Status == http.StatusTooManyRequests:
			if err := sleepContext(ctx, time.Duration(attempt+1)*time.Second); err != nil {
				return err
			}
		default:
			return err
		}
	}
}

func (d *alipanDriver) driveID(ctx context.Context, cfg *storagedomain.Config) (string, error) {
	raw, err := decodeAlipanConfig(cfg.ConfigData)
	if err != nil {
		return "", err
	}
	key, err := d.account(cfg)
	if err != nil {
		return "", err
	}
	if cached, ok := d.drives.Load(key); ok {
		return cached.(string), nil
	}
	var info struct {
		Default  string `json:"default_drive_id"`
		Resource string `json:"resource_drive_id"`
		Backup   string `json:"backup_drive_id"`
	}
	if err := d.call(ctx, cfg, "读取账号信息", "/adrive/v1.0/user/getDriveInfo", nil, &info); err != nil {
		return "", err
	}
	id := info.Default
	switch raw.DriveType {
	case "", "resource":
		id = firstNonEmpty(info.Resource, info.Default)
	case "backup":
		id = firstNonEmpty(info.Backup, info.Default)
	}
	if id == "" {
		return "", &driveAPIError{Provider: "阿里云盘", Op: "读取账号信息", Message: "没有返回空间 ID"}
	}
	d.drives.Store(key, id)
	return id, nil
}

// file 带上 drive_id 调用文件接口。
func (d *alipanDriver) file(ctx context.Context, cfg *storagedomain.Config, op, action string, payload map[string]any, out any) error {
	driveID, err := d.driveID(ctx, cfg)
	if err != nil {
		return err
	}
	payload["drive_id"] = driveID
	return d.call(ctx, cfg, op, "/adrive/v1.0/openFile/"+action, payload, out)
}

func (d *alipanDriver) health(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error) {
	driveID, err := d.driveID(ctx, cfg)
	if err != nil {
		return nil, err
	}
	var space struct {
		Info struct {
			Total int64 `json:"total_size"`
			Used  int64 `json:"used_size"`
		} `json:"personal_space_info"`
	}
	if err := d.call(ctx, cfg, "读取空间用量", "/adrive/v1.0/user/getSpaceInfo", nil, &space); err != nil {
		return nil, err
	}
	return map[string]any{"driveId": driveID, "usedBytes": space.Info.Used, "totalBytes": space.Info.Total}, nil
}

func (d *alipanDriver) list(ctx context.Context, cfg *storagedomain.Config, parentID string, visit func([]driveNode) bool) error {
	marker := ""
	for range driveMaxListPages {
		var page struct {
			Items []struct {
				FileID    string    `json:"file_id"`
				Name      string    `json:"name"`
				Type      string    `json:"type"`
				Size      int64     `json:"size"`
				Hash      string    `json:"content_hash"`
				UpdatedAt time.Time `json:"updated_at"`
			} `json:"items"`
			NextMarker string `json:"next_marker"`
		}
		if err := d.file(ctx, cfg, "列目录", "list", map[string]any{
			"parent_file_id": parentID, "limit": 200, "marker": marker, "order_by": "updated_at", "order_direction": "DESC",
		}, &page); err != nil {
			return err
		}
		nodes := make([]driveNode, 0, len(page.Items))
		for _, item := range page.Items {
			nodes = append(nodes, driveNode{ID: item.FileID, Name: item.Name, Folder: item.Type == "folder", Size: item.Size, Hash: item.Hash, Modified: item.UpdatedAt})
		}
		if !visit(nodes) || page.NextMarker == "" || page.NextMarker == marker {
			return nil
		}
		marker = page.NextMarker
	}
	return errDriveFolderTooLarge("阿里云盘")
}

func (d *alipanDriver) mkdir(ctx context.Context, cfg *storagedomain.Config, parentID, name string) (string, error) {
	var created struct {
		FileID string `json:"file_id"`
	}
	if err := d.file(ctx, cfg, "新建文件夹", "create", map[string]any{
		"parent_file_id": parentID, "name": name, "type": "folder", "check_name_mode": "refuse",
	}, &created); err != nil {
		return "", err
	}
	if created.FileID == "" {
		return "", &driveAPIError{Provider: "阿里云盘", Op: "新建文件夹", Message: "没有返回文件夹 ID"}
	}
	return created.FileID, nil
}

type alipanPart struct {
	Number int    `json:"part_number"`
	URL    string `json:"upload_url,omitempty"`
}

func alipanParts(size int64) (int64, []alipanPart) {
	partSize := alipanPartSize
	for size > partSize*alipanMaxParts {
		partSize *= 2
	}
	parts := make([]alipanPart, max(1, int((size+partSize-1)/partSize)))
	for i := range parts {
		parts[i].Number = i + 1
	}
	return partSize, parts
}

func (d *alipanDriver) put(ctx context.Context, cfg *storagedomain.Config, parentID, name, _ string, content *driveContent) (*driveNode, error) {
	partSize, parts := alipanParts(content.size)
	var created struct {
		FileID      string       `json:"file_id"`
		UploadID    string       `json:"upload_id"`
		Parts       []alipanPart `json:"part_info_list"`
		RapidUpload bool         `json:"rapid_upload"`
	}
	issued := time.Now()
	// 允许同名并存：新文件完整写入之后才清理旧文件，中途失败旧内容还在。
	if err := d.file(ctx, cfg, "创建文件", "create", map[string]any{
		"parent_file_id": parentID, "name": name, "type": "file", "check_name_mode": "ignore", "part_info_list": parts,
	}, &created); err != nil {
		return nil, err
	}
	if created.FileID == "" {
		return nil, &driveAPIError{Provider: "阿里云盘", Op: "创建文件", Message: "没有返回文件 ID"}
	}
	if !created.RapidUpload {
		urls := map[int]string{}
		collect := func(items []alipanPart) {
			for _, item := range items {
				urls[item.Number] = item.URL
			}
		}
		collect(created.Parts)
		renew := func() error {
			var data struct {
				Parts []alipanPart `json:"part_info_list"`
			}
			issued = time.Now()
			if err := d.file(ctx, cfg, "获取上传地址", "getUploadUrl", map[string]any{
				"file_id": created.FileID, "upload_id": created.UploadID, "part_info_list": parts,
			}, &data); err != nil {
				return err
			}
			collect(data.Parts)
			return nil
		}
		for index, part := range parts {
			offset := int64(index) * partSize
			rejected := false
			err := drivePutPart(ctx, d.httpClient, content, offset, min(partSize, content.size-offset),
				func(int) (drivePartRequest, error) {
					if rejected || urls[part.Number] == "" || time.Since(issued) > alipanUploadURLTTL {
						if err := renew(); err != nil {
							return drivePartRequest{}, err
						}
						rejected = false
					}
					if urls[part.Number] == "" {
						return drivePartRequest{}, &driveAPIError{Provider: "阿里云盘", Op: "获取上传地址", Message: "返回的地址为空"}
					}
					return drivePartRequest{Method: http.MethodPut, URL: urls[part.Number]}, nil
				},
				func(resp *driveHTTPResponse) (bool, error) {
					// 409：这一片之前已经传成功。
					if resp.Status == http.StatusOK || resp.Status == http.StatusConflict {
						return false, nil
					}
					rejected = resp.Status == http.StatusForbidden
					return rejected, &driveAPIError{Provider: "阿里云盘", Op: "上传分片", Status: resp.Status, Message: http.StatusText(resp.Status)}
				})
			if err != nil {
				return nil, err
			}
		}
		if err := d.file(ctx, cfg, "完成上传", "complete", map[string]any{"file_id": created.FileID, "upload_id": created.UploadID}, nil); err != nil {
			return nil, err
		}
	}
	if err := d.removeOlder(ctx, cfg, parentID, name, created.FileID); err != nil {
		return nil, err
	}
	return &driveNode{ID: created.FileID, Name: name, Size: content.size}, nil
}

// removeOlder 把同名的旧文件移入回收站。
func (d *alipanDriver) removeOlder(ctx context.Context, cfg *storagedomain.Config, parentID, name, keepID string) error {
	var older []string
	if err := d.list(ctx, cfg, parentID, func(nodes []driveNode) bool {
		for _, node := range nodes {
			if !node.Folder && node.Name == name && node.ID != keepID {
				older = append(older, node.ID)
			}
		}
		return true
	}); err != nil {
		return err
	}
	for _, id := range older {
		if err := d.trash(ctx, cfg, id); err != nil {
			return err
		}
	}
	return nil
}

func (d *alipanDriver) trash(ctx context.Context, cfg *storagedomain.Config, fileID string) error {
	return d.file(ctx, cfg, "删除文件", "recyclebin/trash", map[string]any{"file_id": fileID}, nil)
}

func (d *alipanDriver) link(ctx context.Context, cfg *storagedomain.Config, fileID string) (*storagedomain.DirectLink, error) {
	var data struct {
		URL string `json:"url"`
	}
	if err := d.file(ctx, cfg, "获取下载链接", "getDownloadUrl", map[string]any{"file_id": fileID, "expire_sec": alipanLinkSeconds}, &data); err != nil {
		return nil, err
	}
	return &storagedomain.DirectLink{URL: data.URL, ExpiresAt: time.Now().Add(alipanLinkSeconds*time.Second - 5*time.Minute)}, nil
}
