package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	storagedomain "aegis/internal/domain/storage"
	apperrors "aegis/pkg/errors"
	redislib "github.com/redis/go-redis/v9"
)

// 以文件 ID 寻址的网盘（移动云盘、123 云盘、阿里云盘）共用的提供商。
//
// 对象键是路径，网盘认的是 ID，中间隔着一次逐级查目录。目录 ID 与文件 ID 缓存在 Redis：
// 缓存只用来省请求，查不到或对方不认时丢掉缓存从根目录重查一次。

const (
	// 目录可能在网盘客户端里被移走或删除，缓存留短一些。
	driveFolderCacheTTL = 10 * time.Minute
	driveFileCacheTTL   = 24 * time.Hour
	driveMaxListPages   = 400
)

// driveNode 网盘里的一个文件或文件夹。
type driveNode struct {
	ID       string
	Name     string
	Folder   bool
	Size     int64
	Hash     string
	Modified time.Time
}

// driveDriver 一家网盘的接口。
type driveDriver interface {
	name() string
	// account 标识「哪个账号的哪个根目录」：换账号后旧的 ID 缓存不能再用
	account(cfg *storagedomain.Config) (string, error)
	root(cfg *storagedomain.Config) (string, error)
	health(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error)
	// list 逐页列目录，visit 返回 false 时停止
	list(ctx context.Context, cfg *storagedomain.Config, parentID string, visit func([]driveNode) bool) error
	mkdir(ctx context.Context, cfg *storagedomain.Config, parentID, name string) (string, error)
	// put 写入文件，同名文件被替换
	put(ctx context.Context, cfg *storagedomain.Config, parentID, name, contentType string, content *driveContent) (*driveNode, error)
	link(ctx context.Context, cfg *storagedomain.Config, fileID string) (*storagedomain.DirectLink, error)
	trash(ctx context.Context, cfg *storagedomain.Config, fileID string) error
}

// driveContent 已算好长度与摘要、可按段重读的上传内容。
type driveContent struct {
	*rewindableContent
	MD5    string
	SHA256 string
}

type driveProvider struct {
	driver     driveDriver
	httpClient *http.Client
	redis      *redislib.Client
	keyPrefix  string
	locks      *storageLocks
}

func newDriveProvider(driver driveDriver, httpClient *http.Client, redis *redislib.Client, keyPrefix string) *driveProvider {
	return &driveProvider{driver: driver, httpClient: httpClient, redis: redis, keyPrefix: keyPrefix,
		locks: &storageLocks{redis: redis, prefix: keyPrefix}}
}

func (p *driveProvider) Name() string { return p.driver.name() }

func (p *driveProvider) HealthCheck(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error) {
	return p.driver.health(ctx, cfg)
}

func (p *driveProvider) Upload(ctx context.Context, cfg *storagedomain.Config, input storagedomain.UploadInput) (*storagedomain.StoredObject, error) {
	content, err := newDriveContent(input.Content, input.ContentLength)
	if err != nil {
		return nil, err
	}
	defer content.cleanup()
	dir, name := splitDriveKey(input.ObjectKey)

	folder, cached, err := p.folder(ctx, cfg, dir, true, true)
	if err != nil {
		return nil, err
	}
	node, err := p.driver.put(ctx, cfg, folder, name, input.ContentType, content)
	if err != nil && cached && ctx.Err() == nil {
		// 缓存里的目录可能已在网盘里被删掉：重查一次，确实换了目录才重传。
		fresh, _, folderErr := p.folder(ctx, cfg, dir, true, false)
		if folderErr == nil && fresh != folder {
			node, err = p.driver.put(ctx, cfg, fresh, name, input.ContentType, content)
		}
	}
	if err != nil {
		return nil, err
	}
	p.remember(ctx, cfg, "file", input.ObjectKey, node.ID, driveFileCacheTTL)
	return &storagedomain.StoredObject{
		Bucket:      p.driver.name(),
		Key:         input.ObjectKey,
		FileName:    input.FileName,
		Size:        content.size,
		ContentType: input.ContentType,
		ETag:        content.MD5,
	}, nil
}

func (p *driveProvider) Open(ctx context.Context, cfg *storagedomain.Config, objectKey string) (*storagedomain.ObjectReader, error) {
	link, err := p.DirectLink(ctx, cfg, objectKey, directLinkOptions{})
	if err != nil {
		return nil, err
	}
	resp, err := openDirectLink(ctx, p.httpClient, storageProviderDisplayName(p.Name()), link.URL, nil)
	if err != nil {
		return nil, err
	}
	return driveObjectReader(resp, objectKey), nil
}

// PublicURL 网盘没有永久公开的文件地址；保存配置时已经拦下「公开地址」这种下载方式。
func (p *driveProvider) PublicURL(context.Context, *storagedomain.Config, string, time.Duration) (string, error) {
	return "", fmt.Errorf("%s没有公开文件地址", storageProviderDisplayName(p.Name()))
}

func (p *driveProvider) DirectLink(ctx context.Context, cfg *storagedomain.Config, objectKey string, _ directLinkOptions) (*storagedomain.DirectLink, error) {
	var link *storagedomain.DirectLink
	err := p.withFile(ctx, cfg, objectKey, func(id string) error {
		resolved, err := p.driver.link(ctx, cfg, id)
		if err != nil {
			return err
		}
		if strings.TrimSpace(resolved.URL) == "" {
			return &driveAPIError{Provider: storageProviderDisplayName(p.Name()), Op: "获取下载链接", Message: "返回的地址为空"}
		}
		link = resolved
		return nil
	})
	if err != nil {
		return nil, err
	}
	return link, nil
}

func (p *driveProvider) Delete(ctx context.Context, cfg *storagedomain.Config, objectKey string) error {
	err := p.withFile(ctx, cfg, objectKey, func(id string) error { return p.driver.trash(ctx, cfg, id) })
	p.forget(ctx, cfg, "file", objectKey)
	if isStorageObjectNotFound(err) {
		return nil
	}
	return err
}

// withFile 对一个对象执行操作。文件 ID 先用缓存，操作失败时重查一次，ID 变了才重做。
func (p *driveProvider) withFile(ctx context.Context, cfg *storagedomain.Config, objectKey string, run func(id string) error) error {
	cachedID := p.recall(ctx, cfg, "file", objectKey)
	var cachedErr error
	if cachedID != "" {
		if cachedErr = run(cachedID); cachedErr == nil || ctx.Err() != nil {
			return cachedErr
		}
	}
	node, err := p.find(ctx, cfg, objectKey)
	if err != nil {
		if isStorageObjectNotFound(err) {
			p.forget(ctx, cfg, "file", objectKey)
		}
		return err
	}
	if node.ID == cachedID {
		return cachedErr
	}
	p.remember(ctx, cfg, "file", objectKey, node.ID, driveFileCacheTTL)
	return run(node.ID)
}

// find 按对象键查文件。
func (p *driveProvider) find(ctx context.Context, cfg *storagedomain.Config, objectKey string) (*driveNode, error) {
	dir, name := splitDriveKey(objectKey)
	folder, cached, err := p.folder(ctx, cfg, dir, false, true)
	if err != nil {
		return nil, err
	}
	node, err := p.child(ctx, cfg, folder, name, false)
	if cached && (node == nil || err != nil) && ctx.Err() == nil {
		fresh, _, folderErr := p.folder(ctx, cfg, dir, false, false)
		if folderErr != nil {
			return nil, folderErr
		}
		if fresh != folder {
			node, err = p.child(ctx, cfg, fresh, name, false)
		}
	}
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, errDriveObjectMissing()
	}
	return node, nil
}

// child 在一个目录里按名字找，找到即停。允许重名的网盘按修改时间倒序列出，先遇到的就是最新的。
func (p *driveProvider) child(ctx context.Context, cfg *storagedomain.Config, parentID, name string, folder bool) (*driveNode, error) {
	var found *driveNode
	err := p.driver.list(ctx, cfg, parentID, func(nodes []driveNode) bool {
		for i := range nodes {
			if nodes[i].Folder != folder || nodes[i].Name != name {
				continue
			}
			if found == nil || nodes[i].Modified.After(found.Modified) {
				node := nodes[i]
				found = &node
			}
		}
		return found == nil
	})
	return found, err
}

// folder 逐级解析目录，返回 ID 以及它是否来自缓存。create 时缺哪级建哪级。
func (p *driveProvider) folder(ctx context.Context, cfg *storagedomain.Config, dir string, create, useCache bool) (string, bool, error) {
	current, err := p.driver.root(cfg)
	if err != nil {
		return "", false, err
	}
	if dir == "" {
		return current, false, nil
	}
	if useCache {
		if id := p.recall(ctx, cfg, "folder", dir); id != "" {
			return id, true, nil
		}
	}
	walked, fromCache := "", false
	for _, segment := range strings.Split(dir, "/") {
		walked = path.Join(walked, segment)
		if useCache {
			if id := p.recall(ctx, cfg, "folder", walked); id != "" {
				current, fromCache = id, true
				continue
			}
		}
		node, err := p.child(ctx, cfg, current, segment, true)
		if err != nil {
			return "", false, err
		}
		id := ""
		switch {
		case node != nil:
			id = node.ID
		case create:
			if id, err = p.createFolder(ctx, cfg, current, walked, segment, useCache); err != nil {
				return "", false, err
			}
		case fromCache:
			return p.folder(ctx, cfg, dir, create, false)
		default:
			return "", false, errDriveObjectMissing()
		}
		p.remember(ctx, cfg, "folder", walked, id, driveFolderCacheTTL)
		current = id
	}
	return current, fromCache, nil
}

// createFolder 建目录。网盘大多允许同名目录并存，两个上传同时建就会分成两个，所以跨实例排队、进门后复查。
func (p *driveProvider) createFolder(ctx context.Context, cfg *storagedomain.Config, parentID, walked, name string, useCache bool) (string, error) {
	unlock := p.locks.acquire(ctx, "mkdir:"+p.cacheKey(cfg, "folder", walked), 30*time.Second)
	defer unlock()
	if useCache {
		if id := p.recall(ctx, cfg, "folder", walked); id != "" {
			return id, nil
		}
	}
	node, err := p.child(ctx, cfg, parentID, name, true)
	if err != nil {
		return "", err
	}
	if node != nil {
		return node.ID, nil
	}
	id, err := p.driver.mkdir(ctx, cfg, parentID, name)
	if err != nil {
		return "", err
	}
	// 在锁内记下：对方的列表可能要过一会儿才看得到新目录。
	p.remember(ctx, cfg, "folder", walked, id, driveFolderCacheTTL)
	return id, nil
}

func (p *driveProvider) cacheKey(cfg *storagedomain.Config, kind, key string) string {
	account, err := p.driver.account(cfg)
	if err != nil {
		account = ""
	}
	return fmt.Sprintf("%s:storage:%s:%s:%d:%s", p.keyPrefix, p.driver.name(), kind, cfg.ID, hashSecret(account+"\x00"+key))
}

func (p *driveProvider) recall(ctx context.Context, cfg *storagedomain.Config, kind, key string) string {
	if p.redis == nil {
		return ""
	}
	id, err := p.redis.Get(ctx, p.cacheKey(cfg, kind, key)).Result()
	if err != nil {
		return ""
	}
	return id
}

func (p *driveProvider) remember(ctx context.Context, cfg *storagedomain.Config, kind, key, id string, ttl time.Duration) {
	if p.redis != nil && id != "" {
		_ = p.redis.Set(ctx, p.cacheKey(cfg, kind, key), id, ttl).Err()
	}
}

func (p *driveProvider) forget(ctx context.Context, cfg *storagedomain.Config, kind, key string) {
	if p.redis != nil {
		_ = p.redis.Del(ctx, p.cacheKey(cfg, kind, key)).Err()
	}
}

func splitDriveKey(objectKey string) (dir, name string) {
	key := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(objectKey)), "/")
	dir, name = path.Split(key)
	return strings.Trim(dir, "/"), name
}

func errDriveObjectMissing() error {
	return storageObjectMissingError{apperrors.New(40481, http.StatusNotFound, "资源不可用")}
}

// storageStatusError 把提供商的 HTTP 状态转成错误；404 视为对象不存在，读取转向与池内回退据此继续找。
func storageStatusError(provider, op string, status int) error {
	if status == http.StatusNotFound {
		return errDriveObjectMissing()
	}
	return &driveAPIError{Provider: provider, Op: op, Status: status, Message: http.StatusText(status)}
}

// newDriveContent 准备上传内容：算出真实长度与摘要。声明的长度与实际不符说明内容残缺，直接拒绝。
func newDriveContent(reader io.Reader, declared int64) (*driveContent, error) {
	content, err := newRewindableContent(reader, 0)
	if err != nil {
		return nil, err
	}
	md5Hash, shaHash := md5.New(), sha256.New()
	size, err := io.Copy(io.MultiWriter(md5Hash, shaHash), content.reader)
	if err != nil {
		content.cleanup()
		return nil, err
	}
	if declared > 0 && size != declared {
		content.cleanup()
		return nil, fmt.Errorf("上传内容不完整：收到 %d 字节，应为 %d 字节", size, declared)
	}
	content.size = size
	if err := content.Rewind(); err != nil {
		content.cleanup()
		return nil, err
	}
	return &driveContent{rewindableContent: content, MD5: hex.EncodeToString(md5Hash.Sum(nil)), SHA256: hex.EncodeToString(shaHash.Sum(nil))}, nil
}

// driveObjectReader 把下载响应转成对象读取器。网盘给的类型多为 octet-stream，按扩展名补。
func driveObjectReader(resp *http.Response, objectKey string) *storagedomain.ObjectReader {
	contentType := resp.Header.Get("Content-Type")
	if isGenericContentType(contentType) {
		if byExt := mime.TypeByExtension(strings.ToLower(path.Ext(objectKey))); byExt != "" {
			contentType = byExt
		}
	}
	reader := &storagedomain.ObjectReader{Body: resp.Body, ContentType: contentType, ETag: strings.Trim(resp.Header.Get("ETag"), "\"")}
	if length, err := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64); err == nil {
		reader.Size = length
	}
	return reader
}

// drivePartRequest 一段内容的上传请求；Prefix 与 Suffix 是 multipart 封装的头尾，直接 PUT 时为空。
type drivePartRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Prefix  []byte
	Suffix  []byte
}

// drivePutPart 上传一段内容，网络抖动与对方 5xx 时重试。url 由调用方按次给出，地址过期可以换新的。
func drivePutPart(ctx context.Context, client *http.Client, content *driveContent, offset, size int64,
	request func(attempt int) (drivePartRequest, error), accept func(*driveHTTPResponse) (retry bool, err error)) error {
	const attempts = 4
	var lastErr error
	for attempt := range attempts {
		if attempt > 0 {
			if err := sleepContext(ctx, time.Duration(1<<(attempt-1))*time.Second); err != nil {
				return errors.Join(lastErr, err)
			}
		}
		spec, err := request(attempt)
		if err != nil {
			return err
		}
		section, err := content.Section(offset, size)
		if err != nil {
			return err
		}
		resp, err := driveDo(ctx, client, driveHTTPRequest{
			Method: spec.Method, URL: spec.URL, Headers: spec.Headers,
			Body:   io.MultiReader(bytes.NewReader(spec.Prefix), section, bytes.NewReader(spec.Suffix)),
			Length: int64(len(spec.Prefix)) + size + int64(len(spec.Suffix)),
		})
		_ = section.Close()
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			lastErr = err
			continue
		}
		retry, err := accept(resp)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retry && resp.Status < http.StatusInternalServerError && resp.Status != http.StatusTooManyRequests {
			return err
		}
	}
	return lastErr
}
