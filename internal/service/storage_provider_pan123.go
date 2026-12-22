package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	storagedomain "aegis/internal/domain/storage"
	"golang.org/x/time/rate"
)

// 123 云盘开放平台：https://123yunpan.yuque.com/org-wiki-123yunpan-muaork/cr6ced

const (
	pan123BaseURL     = "https://open-api.123pan.com"
	pan123LinkTTL     = 10 * time.Minute
	pan123SignedTTL   = 30 * time.Minute
	pan123CodeOK      = 0
	pan123CodeAuth    = 401
	pan123CodeLimited = 429
)

// pan123Limits 开放平台按接口限制每秒请求数，超出直接报错；这里先排队。
var pan123Limits = map[string]rate.Limit{
	"/api/v1/access_token":            1,
	"/api/v1/user/info":               1,
	"/api/v2/file/list":               3,
	"/api/v1/file/download_info":      5,
	"/api/v1/direct-link/url":         5,
	"/upload/v1/file/mkdir":           2,
	"/api/v1/file/trash":              2,
	"/upload/v2/file/create":          2,
	"/upload/v2/file/upload_complete": 5,
}

type pan123Driver struct {
	httpClient   *http.Client
	credentials  *storageCredentials
	baseURL      string
	pollInterval time.Duration
	limiters     sync.Map // 开发者账号 + 接口 → *rate.Limiter
	uids         sync.Map // 开发者账号 → uid
	// unlimited 关掉本地排队，测试用
	unlimited bool
}

func newPan123Driver(httpClient *http.Client, credentials *storageCredentials) *pan123Driver {
	return &pan123Driver{httpClient: httpClient, credentials: credentials, baseURL: pan123BaseURL, pollInterval: time.Second}
}

func (d *pan123Driver) name() string { return storagedomain.ProviderPan123 }

func (d *pan123Driver) root(cfg *storagedomain.Config) (string, error) {
	raw, err := decodePan123Config(cfg.ConfigData)
	if err != nil {
		return "", err
	}
	return firstNonEmpty(raw.RootFolderID, "0"), nil
}

func (d *pan123Driver) account(cfg *storagedomain.Config) (string, error) {
	raw, err := decodePan123Config(cfg.ConfigData)
	if err != nil {
		return "", err
	}
	return raw.ClientID + "\x00" + raw.RootFolderID, nil
}

type pan123Reply struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (d *pan123Driver) wait(ctx context.Context, clientID, path string) error {
	limit, ok := pan123Limits[path]
	if !ok || d.unlimited {
		return nil
	}
	limiter, _ := d.limiters.LoadOrStore(clientID+"\x00"+path, rate.NewLimiter(limit, max(1, int(limit))))
	return limiter.(*rate.Limiter).Wait(ctx)
}

func (d *pan123Driver) token(ctx context.Context, cfg *storagedomain.Config, stale string) (string, error) {
	return d.credentials.Token(ctx, cfg, "client_secret", stale, func(ctx context.Context, cfg *storagedomain.Config, _ string) (*driveSession, error) {
		raw, err := decodePan123Config(cfg.ConfigData)
		if err != nil {
			return nil, err
		}
		const path = "/api/v1/access_token"
		if err := d.wait(ctx, raw.ClientID, path); err != nil {
			return nil, err
		}
		resp, err := driveDoJSON(ctx, d.httpClient, http.MethodPost, d.baseURL+path, map[string]string{"Platform": "open_platform"},
			map[string]any{"clientID": raw.ClientID, "clientSecret": raw.ClientSecret})
		if err != nil {
			return nil, err
		}
		var data struct {
			AccessToken string    `json:"accessToken"`
			ExpiredAt   time.Time `json:"expiredAt"`
		}
		if err := parsePan123(resp, "登录", &data); err != nil {
			return nil, err
		}
		if data.AccessToken == "" {
			return nil, &driveAPIError{Provider: "123 云盘", Op: "登录", Message: "没有返回令牌"}
		}
		expires := data.ExpiredAt.Add(-10 * time.Minute)
		if data.ExpiredAt.IsZero() {
			expires = time.Now().Add(24 * time.Hour)
		}
		return &driveSession{Access: data.AccessToken, ExpiresAt: expires}, nil
	})
}

func parsePan123(resp *driveHTTPResponse, op string, out any) error {
	var reply pan123Reply
	if err := json.Unmarshal(resp.Body, &reply); err != nil {
		return &driveAPIError{Provider: "123 云盘", Op: op, Status: resp.Status, Message: "响应无法解析"}
	}
	if reply.Code != pan123CodeOK {
		return &driveAPIError{Provider: "123 云盘", Op: op, Status: resp.Status, Code: strconv.Itoa(reply.Code), Message: reply.Message}
	}
	if out != nil && len(reply.Data) > 0 {
		if err := json.Unmarshal(reply.Data, out); err != nil {
			return &driveAPIError{Provider: "123 云盘", Op: op, Status: resp.Status, Message: "响应内容无法解析"}
		}
	}
	return nil
}

func (d *pan123Driver) call(ctx context.Context, cfg *storagedomain.Config, op, method, path string, query neturl.Values, payload, out any) error {
	raw, err := decodePan123Config(cfg.ConfigData)
	if err != nil {
		return err
	}
	target := d.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	stale := ""
	for attempt := 0; ; attempt++ {
		if err := d.wait(ctx, raw.ClientID, path); err != nil {
			return err
		}
		token, err := d.token(ctx, cfg, stale)
		if err != nil {
			return err
		}
		resp, err := driveDoJSON(ctx, d.httpClient, method, target, map[string]string{"Authorization": "Bearer " + token, "Platform": "open_platform"}, payload)
		if err != nil {
			return err
		}
		err = parsePan123(resp, op, out)
		apiErr, ok := errors.AsType[*driveAPIError](err)
		if !ok || attempt >= 3 {
			return err
		}
		switch apiErr.Code {
		case strconv.Itoa(pan123CodeAuth):
			if stale != "" {
				return err
			}
			stale = token
		case strconv.Itoa(pan123CodeLimited):
			if err := sleepContext(ctx, time.Duration(attempt+1)*600*time.Millisecond); err != nil {
				return err
			}
		default:
			return err
		}
	}
}

type pan123User struct {
	UID            uint64 `json:"uid"`
	SpaceUsed      int64  `json:"spaceUsed"`
	SpacePermanent int64  `json:"spacePermanent"`
	SpaceTemp      int64  `json:"spaceTemp"`
}

func (d *pan123Driver) user(ctx context.Context, cfg *storagedomain.Config) (*pan123User, error) {
	var user pan123User
	if err := d.call(ctx, cfg, "读取账号信息", http.MethodGet, "/api/v1/user/info", nil, nil, &user); err != nil {
		return nil, err
	}
	return &user, nil
}

func (d *pan123Driver) health(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error) {
	user, err := d.user(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{"uid": user.UID, "usedBytes": user.SpaceUsed, "totalBytes": user.SpacePermanent + user.SpaceTemp}, nil
}

func (d *pan123Driver) list(ctx context.Context, cfg *storagedomain.Config, parentID string, visit func([]driveNode) bool) error {
	last := int64(0)
	for range driveMaxListPages {
		query := neturl.Values{"parentFileId": {parentID}, "limit": {"100"}}
		if last > 0 {
			query.Set("lastFileId", strconv.FormatInt(last, 10))
		}
		var page struct {
			LastFileID int64 `json:"lastFileId"`
			FileList   []struct {
				FileID   int64  `json:"fileId"`
				Filename string `json:"filename"`
				Size     int64  `json:"size"`
				Type     int    `json:"type"`
				Etag     string `json:"etag"`
				Trashed  int    `json:"trashed"`
			} `json:"fileList"`
		}
		if err := d.call(ctx, cfg, "列目录", http.MethodGet, "/api/v2/file/list", query, nil, &page); err != nil {
			return err
		}
		nodes := make([]driveNode, 0, len(page.FileList))
		for _, item := range page.FileList {
			// 回收站里的文件也会列出来。
			if item.Trashed != 0 {
				continue
			}
			nodes = append(nodes, driveNode{ID: strconv.FormatInt(item.FileID, 10), Name: item.Filename, Folder: item.Type == 1, Size: item.Size, Hash: item.Etag})
		}
		if !visit(nodes) || page.LastFileID <= 0 || page.LastFileID == last {
			return nil
		}
		last = page.LastFileID
	}
	return errDriveFolderTooLarge("123 云盘")
}

func (d *pan123Driver) mkdir(ctx context.Context, cfg *storagedomain.Config, parentID, name string) (string, error) {
	var created struct {
		DirID int64 `json:"dirID"`
	}
	if err := d.call(ctx, cfg, "新建文件夹", http.MethodPost, "/upload/v1/file/mkdir", nil, map[string]any{"name": name, "parentID": parentID}, &created); err != nil {
		return "", err
	}
	if created.DirID > 0 {
		return strconv.FormatInt(created.DirID, 10), nil
	}
	id := ""
	err := d.list(ctx, cfg, parentID, func(nodes []driveNode) bool {
		for _, node := range nodes {
			if node.Folder && node.Name == name {
				id = node.ID
				return false
			}
		}
		return true
	})
	if err == nil && id == "" {
		err = &driveAPIError{Provider: "123 云盘", Op: "新建文件夹", Message: "没有返回文件夹 ID"}
	}
	return id, err
}

func (d *pan123Driver) put(ctx context.Context, cfg *storagedomain.Config, parentID, name, _ string, content *driveContent) (*driveNode, error) {
	parent, err := strconv.ParseInt(parentID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("123 云盘文件夹 ID 无效：%s", parentID)
	}
	var created struct {
		FileID      int64    `json:"fileID"`
		PreuploadID string   `json:"preuploadID"`
		Reuse       bool     `json:"reuse"`
		SliceSize   int64    `json:"sliceSize"`
		Servers     []string `json:"servers"`
	}
	// duplicate=2：同名文件直接覆盖。
	if err := d.call(ctx, cfg, "创建文件", http.MethodPost, "/upload/v2/file/create", nil, map[string]any{
		"parentFileId": parent, "filename": name, "etag": content.MD5, "size": content.size, "duplicate": 2, "containDir": false,
	}, &created); err != nil {
		return nil, err
	}
	node := func(id int64) *driveNode {
		return &driveNode{ID: strconv.FormatInt(id, 10), Name: name, Size: content.size, Hash: content.MD5}
	}
	if created.Reuse && created.FileID != 0 {
		return node(created.FileID), nil
	}
	if created.PreuploadID == "" || created.SliceSize <= 0 || len(created.Servers) == 0 {
		return nil, &driveAPIError{Provider: "123 云盘", Op: "创建文件", Message: "没有返回上传地址"}
	}
	if err := d.putSlices(ctx, cfg, strings.TrimRight(created.Servers[0], "/"), created.PreuploadID, name, created.SliceSize, content); err != nil {
		return nil, err
	}
	id, err := d.finish(ctx, cfg, created.PreuploadID)
	if err != nil {
		return nil, err
	}
	return node(id), nil
}

func (d *pan123Driver) putSlices(ctx context.Context, cfg *storagedomain.Config, server, preuploadID, name string, sliceSize int64, content *driveContent) error {
	for number, offset := 1, int64(0); offset < content.size || number == 1; number, offset = number+1, offset+sliceSize {
		size := min(sliceSize, content.size-offset)
		digest := md5.New()
		section, err := content.Section(offset, size)
		if err != nil {
			return err
		}
		_, err = io.Copy(digest, section)
		_ = section.Close()
		if err != nil {
			return err
		}

		var form bytes.Buffer
		writer := multipart.NewWriter(&form)
		for _, field := range [][2]string{
			{"preuploadID", preuploadID}, {"sliceNo", strconv.Itoa(number)}, {"sliceMD5", hex.EncodeToString(digest.Sum(nil))},
		} {
			if err := writer.WriteField(field[0], field[1]); err != nil {
				return err
			}
		}
		if _, err := writer.CreateFormFile("slice", name+".part"+strconv.Itoa(number)); err != nil {
			return err
		}
		headLength := form.Len()
		if err := writer.Close(); err != nil {
			return err
		}
		head, tail := form.Bytes()[:headLength], form.Bytes()[headLength:]

		stale, used := "", ""
		err = drivePutPart(ctx, d.httpClient, content, offset, size,
			func(int) (drivePartRequest, error) {
				token, err := d.token(ctx, cfg, stale)
				if err != nil {
					return drivePartRequest{}, err
				}
				used = token
				return drivePartRequest{Method: http.MethodPost, URL: server + "/upload/v2/file/slice", Prefix: head, Suffix: tail, Headers: map[string]string{
					"Authorization": "Bearer " + token, "Platform": "open_platform", "Content-Type": writer.FormDataContentType(),
				}}, nil
			},
			func(resp *driveHTTPResponse) (bool, error) {
				err := parsePan123(resp, "上传分片", nil)
				if apiErr, ok := errors.AsType[*driveAPIError](err); ok && apiErr.Code == strconv.Itoa(pan123CodeAuth) {
					stale = used
				}
				return true, err
			})
		if err != nil {
			return err
		}
	}
	return nil
}

// finish 合并分片。对方要校验整个文件，校验完成之前接口返回未完成或「正在校验」。
func (d *pan123Driver) finish(ctx context.Context, cfg *storagedomain.Config, preuploadID string) (int64, error) {
	var lastErr error
	for range 120 {
		var result struct {
			Completed bool  `json:"completed"`
			FileID    int64 `json:"fileID"`
		}
		lastErr = d.call(ctx, cfg, "完成上传", http.MethodPost, "/upload/v2/file/upload_complete", nil, map[string]any{"preuploadID": preuploadID}, &result)
		if lastErr == nil && result.Completed && result.FileID != 0 {
			return result.FileID, nil
		}
		if err := sleepContext(ctx, d.pollInterval); err != nil {
			return 0, errors.Join(lastErr, err)
		}
	}
	if lastErr == nil {
		lastErr = &driveAPIError{Provider: "123 云盘", Op: "完成上传", Message: "等待文件校验超时"}
	}
	return 0, lastErr
}

func (d *pan123Driver) trash(ctx context.Context, cfg *storagedomain.Config, fileID string) error {
	id, err := strconv.ParseInt(fileID, 10, 64)
	if err != nil {
		return err
	}
	return d.call(ctx, cfg, "删除文件", http.MethodPost, "/api/v1/file/trash", nil, map[string]any{"fileIDs": []int64{id}}, nil)
}

func (d *pan123Driver) link(ctx context.Context, cfg *storagedomain.Config, fileID string) (*storagedomain.DirectLink, error) {
	raw, err := decodePan123Config(cfg.ConfigData)
	if err != nil {
		return nil, err
	}
	if !raw.DirectLink {
		var data struct {
			DownloadURL string `json:"downloadUrl"`
		}
		if err := d.call(ctx, cfg, "获取下载链接", http.MethodGet, "/api/v1/file/download_info", neturl.Values{"fileId": {fileID}}, nil, &data); err != nil {
			return nil, err
		}
		return &storagedomain.DirectLink{URL: data.DownloadURL, ExpiresAt: time.Now().Add(pan123LinkTTL)}, nil
	}
	var data struct {
		URL string `json:"url"`
	}
	if err := d.call(ctx, cfg, "获取直链", http.MethodGet, "/api/v1/direct-link/url", neturl.Values{"fileID": {fileID}}, nil, &data); err != nil {
		return nil, err
	}
	expires := time.Now().Add(pan123SignedTTL)
	link := data.URL
	if raw.DirectLinkSecret != "" {
		uid, err := d.uid(ctx, cfg, raw.ClientID)
		if err != nil {
			return nil, err
		}
		random, err := randomHex(16)
		if err != nil {
			return nil, err
		}
		if link, err = signPan123URL(data.URL, raw.DirectLinkSecret, random, uid, expires); err != nil {
			return nil, err
		}
	}
	return &storagedomain.DirectLink{URL: link, ExpiresAt: expires}, nil
}

func (d *pan123Driver) uid(ctx context.Context, cfg *storagedomain.Config, clientID string) (uint64, error) {
	if cached, ok := d.uids.Load(clientID); ok {
		return cached.(uint64), nil
	}
	user, err := d.user(ctx, cfg)
	if err != nil {
		return 0, err
	}
	d.uids.Store(clientID, user.UID)
	return user.UID, nil
}

// signPan123URL 直链鉴权：auth_key = 到期时间-随机串-uid-md5(路径-到期时间-随机串-uid-密钥)。
func signPan123URL(link, secret, random string, uid uint64, expires time.Time) (string, error) {
	parsed, err := neturl.Parse(link)
	if err != nil {
		return "", errors.New("123 云盘返回的直链无效")
	}
	sum := md5.Sum(fmt.Appendf(nil, "%s-%d-%s-%d-%s", parsed.Path, expires.Unix(), random, uid, secret))
	query := parsed.Query()
	query.Set("auth_key", fmt.Sprintf("%d-%s-%d-%s", expires.Unix(), random, uid, hex.EncodeToString(sum[:])))
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
