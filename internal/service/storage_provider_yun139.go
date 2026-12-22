package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	neturl "net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	storagedomain "aegis/internal/domain/storage"
	apperrors "aegis/pkg/errors"
	"go.uber.org/zap"
)

// 中国移动云盘（个人云，新版接口）。官方没有开放平台，接口形态参考 OpenList 的 139 驱动
// （https://github.com/OpenListTeam/OpenList，AGPL-3.0），这里按协议独立实现。

const (
	yun139RouteURL   = "https://user-njs.yun.139.com/user/route/qryRoutePolicy"
	yun139RefreshURL = "https://aas.caiyun.feixin.10086.cn:443/tellin/authTokenRefresh.do"
	yun139Origin     = "https://yun.139.com"

	// 凭据剩余不足 15 天时换新，换新后重新计 30 天。
	yun139RenewBefore = 15 * 24 * time.Hour
	yun139PartSize    = int64(100 << 20)
	yun139BigPartSize = int64(512 << 20)
	yun139PartBatch   = 100
	yun139LinkTTL     = 14 * time.Minute

	yun139DeviceInfo = "||9|7.14.0|chrome|120.0.0.0|||windows 10||zh-CN|||"
)

// chinaStandardTime 移动云盘的签名时间戳按北京时间校验。
var chinaStandardTime = time.FixedZone("CST", 8*3600)

type yun139Driver struct {
	httpClient  *http.Client
	credentials *storageCredentials
	routeURL    string
	refreshURL  string
	hosts       sync.Map // 账号 → yun139Host
}

type yun139Host struct {
	url     string
	expires time.Time
}

func newYun139Driver(httpClient *http.Client, credentials *storageCredentials) *yun139Driver {
	return &yun139Driver{httpClient: httpClient, credentials: credentials,
		routeURL: yun139RouteURL, refreshURL: yun139RefreshURL}
}

func (d *yun139Driver) name() string { return storagedomain.ProviderYun139 }

func (d *yun139Driver) root(cfg *storagedomain.Config) (string, error) {
	raw, err := decodeYun139Config(cfg.ConfigData)
	if err != nil {
		return "", err
	}
	return firstNonEmpty(raw.RootFolderID, "/"), nil
}

func (d *yun139Driver) account(cfg *storagedomain.Config) (string, error) {
	raw, err := decodeYun139Config(cfg.ConfigData)
	if err != nil {
		return "", err
	}
	auth, err := parseYun139Authorization(raw.Authorization)
	if err != nil {
		return "", err
	}
	return auth.account + "\x00" + raw.RootFolderID, nil
}

// yun139Authorization 凭据解开后是「前缀:手机号:令牌」，令牌以 | 分段，第四段是到期毫秒数。
type yun139Authorization struct {
	prefix, account, token string
	expiresAt              time.Time
}

func (a yun139Authorization) encode() string {
	return base64.StdEncoding.EncodeToString([]byte(a.prefix + ":" + a.account + ":" + a.token))
}

func parseYun139Authorization(raw string) (yun139Authorization, error) {
	invalid := apperrors.New(40135, http.StatusBadRequest, "移动云盘 Authorization 格式不正确，请重新从网页版复制")
	value := strings.TrimSpace(raw)
	if len(value) > 6 && strings.EqualFold(value[:6], "basic ") {
		value = strings.TrimSpace(value[6:])
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return yun139Authorization{}, invalid
	}
	parts := strings.SplitN(string(decoded), ":", 3)
	if len(parts) != 3 || parts[1] == "" {
		return yun139Authorization{}, invalid
	}
	segments := strings.Split(parts[2], "|")
	if len(segments) < 4 {
		return yun139Authorization{}, invalid
	}
	expires, err := strconv.ParseInt(segments[3], 10, 64)
	if err != nil {
		return yun139Authorization{}, invalid
	}
	return yun139Authorization{prefix: parts[0], account: parts[1], token: parts[2], expiresAt: time.UnixMilli(expires)}, nil
}

func (d *yun139Driver) authorization(ctx context.Context, cfg *storagedomain.Config, stale string) (yun139Authorization, error) {
	access, err := d.credentials.Token(ctx, cfg, "authorization", stale, func(ctx context.Context, _ *storagedomain.Config, secret string) (*driveSession, error) {
		auth, err := parseYun139Authorization(secret)
		if err != nil {
			return nil, err
		}
		remaining := time.Until(auth.expiresAt)
		if remaining <= 0 {
			return nil, apperrors.New(40135, http.StatusBadRequest, "移动云盘登录已过期，请重新填写 Authorization")
		}
		if remaining > yun139RenewBefore {
			return &driveSession{Access: auth.encode(), ExpiresAt: auth.expiresAt.Add(-yun139RenewBefore)}, nil
		}
		renewed, err := d.renew(ctx, auth)
		if err != nil {
			// 还没到期：先用着，一小时后再试。
			d.credentials.log.Warn("移动云盘登录续期失败", zap.Int64("config_id", cfg.ID), zap.Time("expires_at", auth.expiresAt), zap.Error(err))
			return &driveSession{Access: auth.encode(), ExpiresAt: time.Now().Add(min(time.Hour, remaining))}, nil
		}
		expires := renewed.expiresAt.Add(-yun139RenewBefore)
		if time.Until(expires) < time.Hour {
			expires = time.Now().Add(time.Hour)
		}
		return &driveSession{Access: renewed.encode(), ExpiresAt: expires, NextSecret: renewed.encode()}, nil
	})
	if err != nil {
		return yun139Authorization{}, err
	}
	return parseYun139Authorization(access)
}

func (d *yun139Driver) renew(ctx context.Context, auth yun139Authorization) (yun139Authorization, error) {
	payload, err := xml.Marshal(struct {
		XMLName    xml.Name `xml:"root"`
		Token      string   `xml:"token"`
		Account    string   `xml:"account"`
		ClientType string   `xml:"clienttype"`
	}{Token: auth.token, Account: auth.account, ClientType: "656"})
	if err != nil {
		return yun139Authorization{}, err
	}
	resp, err := driveDo(ctx, d.httpClient, driveHTTPRequest{Method: http.MethodPost, URL: d.refreshURL,
		Headers: map[string]string{"Content-Type": "application/xml"}, Body: bytes.NewReader(payload), Length: int64(len(payload))})
	if err != nil {
		return yun139Authorization{}, err
	}
	var result struct {
		Return string `xml:"return"`
		Token  string `xml:"token"`
		Desc   string `xml:"desc"`
	}
	if err := xml.Unmarshal(resp.Body, &result); err != nil || result.Return != "0" || result.Token == "" {
		return yun139Authorization{}, &driveAPIError{Provider: "移动云盘", Op: "续期登录", Status: resp.Status, Code: result.Return, Message: result.Desc}
	}
	return parseYun139Authorization(yun139Authorization{prefix: auth.prefix, account: auth.account, token: result.Token}.encode())
}

// yun139Sign 请求签名：正文按 encodeURIComponent 转义后逐字符排序，取 Base64 的 MD5，
// 再与「时间:随机串」的 MD5 拼接取一次 MD5。
func yun139Sign(body, timestamp, random string) string {
	escaped := strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(neturl.QueryEscape(body))
	sorted := []byte(escaped)
	slices.Sort(sorted)
	digest := func(value string) string {
		sum := md5.Sum([]byte(value))
		return hex.EncodeToString(sum[:])
	}
	return strings.ToUpper(digest(digest(base64.StdEncoding.EncodeToString(sorted)) + digest(timestamp+":"+random)))
}

type yun139Reply struct {
	Success bool            `json:"success"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (d *yun139Driver) send(ctx context.Context, auth yun139Authorization, op, url string, payload, out any, extra map[string]string) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	random, err := randomHex(8)
	if err != nil {
		return err
	}
	timestamp := time.Now().In(chinaStandardTime).Format("2006-01-02 15:04:05")
	headers := map[string]string{
		"Accept":              "application/json, text/plain, */*",
		"Content-Type":        "application/json",
		"Authorization":       "Basic " + auth.encode(),
		"CMS-DEVICE":          "default",
		"mcloud-channel":      "1000101",
		"mcloud-client":       "10701",
		"mcloud-sign":         timestamp + "," + random + "," + yun139Sign(string(body), timestamp, random),
		"mcloud-version":      "7.14.0",
		"Origin":              yun139Origin,
		"Referer":             yun139Origin + "/w/",
		"x-DeviceInfo":        yun139DeviceInfo,
		"x-huawei-channelSrc": "10000034",
		"x-inner-ntwk":        "2",
		"x-m4c-caller":        "PC",
		"x-m4c-src":           "10002",
		"x-SvcType":           "1",
	}
	for key, value := range extra {
		headers[key] = value
	}
	resp, err := driveDo(ctx, d.httpClient, driveHTTPRequest{Method: http.MethodPost, URL: url, Headers: headers, Body: bytes.NewReader(body), Length: int64(len(body))})
	if err != nil {
		return err
	}
	var reply yun139Reply
	if err := json.Unmarshal(resp.Body, &reply); err != nil {
		return &driveAPIError{Provider: "移动云盘", Op: op, Status: resp.Status, Message: "响应无法解析"}
	}
	if !reply.Success {
		return &driveAPIError{Provider: "移动云盘", Op: op, Status: resp.Status, Code: reply.Code, Message: reply.Message}
	}
	if out != nil && len(reply.Data) > 0 {
		if err := json.Unmarshal(reply.Data, out); err != nil {
			return &driveAPIError{Provider: "移动云盘", Op: op, Status: resp.Status, Message: "响应内容无法解析"}
		}
	}
	return nil
}

// host 个人云的接口地址由路由服务按账号分配。
func (d *yun139Driver) host(ctx context.Context, auth yun139Authorization) (string, error) {
	if cached, ok := d.hosts.Load(auth.account); ok {
		if entry := cached.(yun139Host); time.Now().Before(entry.expires) {
			return entry.url, nil
		}
	}
	var data struct {
		RoutePolicyList []struct {
			ModName  string `json:"modName"`
			HTTPSURL string `json:"httpsUrl"`
		} `json:"routePolicyList"`
	}
	payload := map[string]any{
		"userInfo":    map[string]any{"userType": 1, "accountType": 1, "accountName": auth.account},
		"modAddrType": 1,
	}
	if err := d.send(ctx, auth, "查询接口地址", d.routeURL, payload, &data, map[string]string{"Inner-Hcy-Router-Https": "1"}); err != nil {
		return "", err
	}
	for _, policy := range data.RoutePolicyList {
		if policy.ModName == "personal" && policy.HTTPSURL != "" {
			host := strings.TrimRight(policy.HTTPSURL, "/")
			d.hosts.Store(auth.account, yun139Host{url: host, expires: time.Now().Add(time.Hour)})
			return host, nil
		}
	}
	return "", &driveAPIError{Provider: "移动云盘", Op: "查询接口地址", Message: "没有返回个人云地址"}
}

func (d *yun139Driver) call(ctx context.Context, cfg *storagedomain.Config, op, path string, payload, out any) error {
	auth, err := d.authorization(ctx, cfg, "")
	if err != nil {
		return err
	}
	host, err := d.host(ctx, auth)
	if err != nil {
		return err
	}
	return d.send(ctx, auth, op, host+path, payload, out, map[string]string{
		"Caller":               "web",
		"Mcloud-Route":         "001",
		"X-Yun-Api-Version":    "v1",
		"X-Yun-App-Channel":    "10000034",
		"X-Yun-Channel-Source": "10000034",
		"X-Yun-Client-Info":    yun139DeviceInfo + "dW5kZWZpbmVk||",
		"X-Yun-Module-Type":    "100",
		"X-Yun-Svc-Type":       "1",
	})
}

func (d *yun139Driver) health(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error) {
	root, err := d.root(cfg)
	if err != nil {
		return nil, err
	}
	entries := 0
	if err := d.list(ctx, cfg, root, func(nodes []driveNode) bool { entries = len(nodes); return false }); err != nil {
		return nil, err
	}
	auth, err := d.authorization(ctx, cfg, "")
	if err != nil {
		return nil, err
	}
	return map[string]any{"account": maskYun139Account(auth.account), "entries": entries, "credentialExpiresAt": auth.expiresAt}, nil
}

func maskYun139Account(account string) string {
	if len(account) < 8 {
		return "***"
	}
	return account[:3] + "****" + account[len(account)-4:]
}

type yun139Item struct {
	FileID    string `json:"fileId"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Type      string `json:"type"`
	UpdatedAt string `json:"updatedAt"`
}

func (d *yun139Driver) list(ctx context.Context, cfg *storagedomain.Config, parentID string, visit func([]driveNode) bool) error {
	cursor := ""
	for range driveMaxListPages {
		var page struct {
			Items          []yun139Item `json:"items"`
			NextPageCursor string       `json:"nextPageCursor"`
		}
		if err := d.call(ctx, cfg, "列目录", "/file/list", map[string]any{
			"imageThumbnailStyleList": []string{"Small", "Large"},
			"orderBy":                 "updated_at",
			"orderDirection":          "DESC",
			"pageInfo":                map[string]any{"pageCursor": cursor, "pageSize": 100},
			"parentFileId":            parentID,
		}, &page); err != nil {
			return err
		}
		nodes := make([]driveNode, 0, len(page.Items))
		for _, item := range page.Items {
			modified, _ := time.Parse("2006-01-02T15:04:05.999-07:00", item.UpdatedAt)
			nodes = append(nodes, driveNode{ID: item.FileID, Name: item.Name, Folder: item.Type == "folder", Size: item.Size, Modified: modified})
		}
		if !visit(nodes) || page.NextPageCursor == "" || page.NextPageCursor == cursor {
			return nil
		}
		cursor = page.NextPageCursor
	}
	return errDriveFolderTooLarge("移动云盘")
}

func (d *yun139Driver) mkdir(ctx context.Context, cfg *storagedomain.Config, parentID, name string) (string, error) {
	var created struct {
		FileID string `json:"fileId"`
	}
	if err := d.call(ctx, cfg, "新建文件夹", "/file/create", map[string]any{
		"parentFileId": parentID, "name": name, "description": "", "type": "folder", "fileRenameMode": "force_rename",
	}, &created); err != nil {
		return "", err
	}
	if created.FileID == "" {
		return "", &driveAPIError{Provider: "移动云盘", Op: "新建文件夹", Message: "没有返回文件夹 ID"}
	}
	return created.FileID, nil
}

type yun139Part struct {
	PartNumber      int   `json:"partNumber"`
	PartSize        int64 `json:"partSize"`
	ParallelHashCtx struct {
		PartOffset int64 `json:"partOffset"`
	} `json:"parallelHashCtx"`
}

type yun139UploadURL struct {
	PartNumber int    `json:"partNumber"`
	UploadURL  string `json:"uploadUrl"`
}

func yun139Parts(size int64) []yun139Part {
	partSize := yun139PartSize
	if size > 30<<30 {
		partSize = yun139BigPartSize
	}
	count := max(1, int((size+partSize-1)/partSize))
	parts := make([]yun139Part, count)
	for i := range parts {
		offset := int64(i) * partSize
		parts[i].PartNumber = i + 1
		parts[i].PartSize = min(size-offset, partSize)
		parts[i].ParallelHashCtx.PartOffset = offset
	}
	return parts
}

func (d *yun139Driver) put(ctx context.Context, cfg *storagedomain.Config, parentID, name, _ string, content *driveContent) (*driveNode, error) {
	parts := yun139Parts(content.size)
	var created struct {
		FileID    string            `json:"fileId"`
		FileName  string            `json:"fileName"`
		PartInfos []yun139UploadURL `json:"partInfos"`
		Exist     bool              `json:"exist"`
		UploadID  string            `json:"uploadId"`
	}
	if err := d.call(ctx, cfg, "创建文件", "/file/create", map[string]any{
		"contentHash":          content.SHA256,
		"contentHashAlgorithm": "SHA256",
		"contentType":          "application/octet-stream",
		"parallelUpload":       false,
		"partInfos":            parts[:min(len(parts), yun139PartBatch)],
		"size":                 content.size,
		"parentFileId":         parentID,
		"name":                 name,
		"type":                 "file",
		"fileRenameMode":       "auto_rename",
	}, &created); err != nil {
		return nil, err
	}
	// exist：同名且内容相同，网盘直接沿用已有文件。
	if created.Exist {
		if created.FileID != "" {
			return &driveNode{ID: created.FileID, Name: name, Size: content.size}, nil
		}
		return d.findFile(ctx, cfg, parentID, name)
	}
	if created.FileID == "" {
		return nil, &driveAPIError{Provider: "移动云盘", Op: "创建文件", Message: "没有返回文件 ID"}
	}
	// 没有分片地址说明命中秒传，内容不用再传。
	if len(created.PartInfos) > 0 {
		refresh := func(batch []yun139Part) (map[int]string, error) {
			auth, err := d.authorization(ctx, cfg, "")
			if err != nil {
				return nil, err
			}
			var data struct {
				PartInfos []yun139UploadURL `json:"partInfos"`
			}
			if err := d.call(ctx, cfg, "获取上传地址", "/file/getUploadUrl", map[string]any{
				"fileId": created.FileID, "uploadId": created.UploadID, "partInfos": batch,
				"commonAccountInfo": map[string]any{"account": auth.account, "accountType": 1},
			}, &data); err != nil {
				return nil, err
			}
			return yun139UploadURLs(data.PartInfos), nil
		}
		urls := yun139UploadURLs(created.PartInfos)
		for start := 0; start < len(parts); start += yun139PartBatch {
			batch := parts[start:min(start+yun139PartBatch, len(parts))]
			if start > 0 {
				var err error
				if urls, err = refresh(batch); err != nil {
					return nil, err
				}
			}
			if err := d.putParts(ctx, content, batch, urls, refresh); err != nil {
				return nil, err
			}
		}
		if err := d.call(ctx, cfg, "完成上传", "/file/complete", map[string]any{
			"contentHash": content.SHA256, "contentHashAlgorithm": "SHA256",
			"fileId": created.FileID, "uploadId": created.UploadID,
		}, nil); err != nil {
			return nil, err
		}
	}
	if created.FileName != "" && created.FileName != name {
		if err := d.replace(ctx, cfg, parentID, name, created.FileID); err != nil {
			return nil, err
		}
	}
	return &driveNode{ID: created.FileID, Name: name, Size: content.size}, nil
}

func yun139UploadURLs(items []yun139UploadURL) map[int]string {
	urls := make(map[int]string, len(items))
	for _, item := range items {
		urls[item.PartNumber] = item.UploadURL
	}
	return urls
}

func (d *yun139Driver) putParts(ctx context.Context, content *driveContent, batch []yun139Part, urls map[int]string, refresh func([]yun139Part) (map[int]string, error)) error {
	for index, part := range batch {
		expired := false
		err := drivePutPart(ctx, d.httpClient, content, part.ParallelHashCtx.PartOffset, part.PartSize,
			func(int) (drivePartRequest, error) {
				if expired || urls[part.PartNumber] == "" {
					fresh, err := refresh(batch[index:])
					if err != nil {
						return drivePartRequest{}, err
					}
					urls, expired = fresh, false
				}
				if urls[part.PartNumber] == "" {
					return drivePartRequest{}, &driveAPIError{Provider: "移动云盘", Op: "获取上传地址", Message: fmt.Sprintf("缺少第 %d 片的地址", part.PartNumber)}
				}
				return drivePartRequest{Method: http.MethodPut, URL: urls[part.PartNumber], Headers: map[string]string{
					"Content-Type": "application/octet-stream", "Origin": yun139Origin, "Referer": yun139Origin + "/",
				}}, nil
			},
			func(resp *driveHTTPResponse) (bool, error) {
				if resp.Status == http.StatusOK {
					return false, nil
				}
				var detail struct {
					Code    string `xml:"Code"`
					Message string `xml:"Message"`
				}
				_ = xml.Unmarshal(resp.Body, &detail)
				expired = resp.Status == http.StatusForbidden &&
					(detail.Code == "RequestExpired" || detail.Code == "AccessDenied" && detail.Message == "Request has expired")
				return expired, &driveAPIError{Provider: "移动云盘", Op: "上传分片", Status: resp.Status, Code: detail.Code, Message: detail.Message}
			})
		if err != nil {
			return err
		}
	}
	return nil
}

// replace 同名文件已存在时网盘会给新文件改名：旧文件让出名字，新文件改回来，最后才把旧文件移入回收站。
// 任何一步失败，新旧两份内容都还在网盘里。
func (d *yun139Driver) replace(ctx context.Context, cfg *storagedomain.Config, parentID, name, newID string) error {
	old, err := d.findFile(ctx, cfg, parentID, name)
	if err != nil && !isStorageObjectNotFound(err) {
		return err
	}
	if old != nil && old.ID != newID {
		suffix, err := randomHex(4)
		if err != nil {
			return err
		}
		if err := d.rename(ctx, cfg, old.ID, name+".old-"+suffix); err != nil {
			return err
		}
	}
	if err := d.rename(ctx, cfg, newID, name); err != nil {
		return err
	}
	if old != nil && old.ID != newID {
		return d.trash(ctx, cfg, old.ID)
	}
	return nil
}

func (d *yun139Driver) findFile(ctx context.Context, cfg *storagedomain.Config, parentID, name string) (*driveNode, error) {
	var found *driveNode
	err := d.list(ctx, cfg, parentID, func(nodes []driveNode) bool {
		for i := range nodes {
			if !nodes[i].Folder && nodes[i].Name == name {
				found = &nodes[i]
				return false
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, errDriveObjectMissing()
	}
	return found, nil
}

func (d *yun139Driver) rename(ctx context.Context, cfg *storagedomain.Config, fileID, name string) error {
	return d.call(ctx, cfg, "重命名", "/file/update", map[string]any{"fileId": fileID, "name": name, "description": ""}, nil)
}

func (d *yun139Driver) trash(ctx context.Context, cfg *storagedomain.Config, fileID string) error {
	return d.call(ctx, cfg, "删除文件", "/recyclebin/batchTrash", map[string]any{"fileIds": []string{fileID}}, nil)
}

func (d *yun139Driver) link(ctx context.Context, cfg *storagedomain.Config, fileID string) (*storagedomain.DirectLink, error) {
	var data struct {
		URL       string `json:"url"`
		CDNURL    string `json:"cdnUrl"`
		CDNSwitch bool   `json:"cdnSwitch"`
	}
	if err := d.call(ctx, cfg, "获取下载链接", "/file/getDownloadUrl", map[string]any{"fileId": fileID}, &data); err != nil {
		return nil, err
	}
	link := data.URL
	if data.CDNSwitch && data.CDNURL != "" {
		link = data.CDNURL
	}
	return &storagedomain.DirectLink{URL: link, ExpiresAt: yun139LinkExpiry(link, time.Now())}, nil
}

// yun139LinkExpiry 地址带 S3 签名参数时按参数算到期时间，留一分钟余量；没有时按 14 分钟。
func yun139LinkExpiry(link string, now time.Time) time.Time {
	fallback := now.Add(yun139LinkTTL)
	parsed, err := neturl.Parse(link)
	if err != nil {
		return fallback
	}
	query := parsed.Query()
	signedAt, err := time.Parse("20060102T150405Z", query.Get("X-Amz-Date"))
	if err != nil {
		return fallback
	}
	seconds, err := strconv.Atoi(query.Get("X-Amz-Expires"))
	if err != nil || seconds <= 60 {
		return fallback
	}
	return signedAt.Add(time.Duration(seconds)*time.Second - time.Minute)
}

func errDriveFolderTooLarge(provider string) error {
	return &driveAPIError{Provider: provider, Op: "列目录", Message: fmt.Sprintf("目录里的文件过多，超过 %d 页", driveMaxListPages)}
}
