package service

import (
	"fmt"
	"io"
	"os"
	"sync"
)

// rewindableContent 让上传内容可以从头再读一遍：存储池换成员重试时要把同一份内容再传一次。
//
// 本身能 Seek 的（multipart 文件、bytes.Reader、os.File）只记下起点；
// 不能 Seek 的流落到临时文件 —— 不读进内存，几百 MB 的安装包也不会把进程撑爆。
type rewindableContent struct {
	reader  io.ReadSeeker
	start   int64
	size    int64
	cleanup func()
}

func newRewindableContent(content io.Reader, declared int64) (*rewindableContent, error) {
	if content == nil {
		return nil, fmt.Errorf("上传内容为空")
	}
	if seeker, ok := content.(io.ReadSeeker); ok {
		start, err := seeker.Seek(0, io.SeekCurrent)
		if err == nil {
			size := declared
			if size <= 0 {
				end, endErr := seeker.Seek(0, io.SeekEnd)
				if endErr != nil {
					return nil, endErr
				}
				size = end - start
			}
			if _, err := seeker.Seek(start, io.SeekStart); err != nil {
				return nil, err
			}
			return &rewindableContent{reader: seeker, start: start, size: size, cleanup: func() {}}, nil
		}
	}
	file, err := os.CreateTemp("", "aegis-upload-*")
	if err != nil {
		return nil, err
	}
	remove := func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}
	size, err := io.Copy(file, content)
	if err != nil {
		remove()
		return nil, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		remove()
		return nil, err
	}
	return &rewindableContent{reader: file, size: size, cleanup: remove}, nil
}

// Rewind 回到内容开头。
func (r *rewindableContent) Rewind() error {
	_, err := r.reader.Seek(r.start, io.SeekStart)
	return err
}

// Section 从 offset 起、长 size 的一段内容。用完必须 Close 才能读下一段。
func (r *rewindableContent) Section(offset, size int64) (*contentLease, error) {
	if _, err := r.reader.Seek(r.start+offset, io.SeekStart); err != nil {
		return nil, err
	}
	return newContentLease(io.LimitReader(r.reader, size)), nil
}

// contentLease 一次请求对上传内容的占用。
//
// http.Transport 在请求取消、超时之后可能还有协程在读请求体，这时回到开头重传会读乱。
// Close 等进行中的读取结束，之后的读取一律返回错误，内容就可以安全地重读了。
type contentLease struct {
	mu     sync.Mutex
	reader io.Reader
	closed bool
}

func newContentLease(reader io.Reader) *contentLease { return &contentLease{reader: reader} }

// newSeekableLease 占用一份可回退的内容，读与回退都受 Close 约束。start 是内容在 content 里的起点，
// 对使用者来说就是位置 0：有的 SDK 会直接回到 0 再读。
func newSeekableLease(content io.ReadSeeker, start int64) *seekableLease {
	return &seekableLease{contentLease: contentLease{reader: content}, seeker: content, start: start}
}

type seekableLease struct {
	contentLease
	seeker io.Seeker
	start  int64
}

func (l *seekableLease) Seek(offset int64, whence int) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	if whence == io.SeekStart {
		offset += l.start
	}
	position, err := l.seeker.Seek(offset, whence)
	return position - l.start, err
}

func (l *contentLease) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	return l.reader.Read(p)
}

func (l *contentLease) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return nil
}
