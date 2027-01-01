package mineru

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

var _ extractor.Parser = (*Client)(nil)

// SupportedFormats 返回常用扩展名，实际支持范围取决于服务端部署。
func (c *Client) SupportedFormats() []string {
	return []string{".pdf", ".png", ".jpg", ".jpeg", ".webp", ".bmp", ".tif", ".tiff", ".docx", ".pptx", ".xlsx", ".html", ".htm", ".csv", ".tsv", ".ofd"}
}

// Parse 解析单个文件并转换为知识库布局，使用 context 控制上传、等待和下载。
func (c *Client) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	in.Filename = filepath.Base(in.Filename)
	var body io.ReadCloser
	var err error
	contentList := c.protocol == "legacy" || c.protocol == "batch"
	if c.protocol == "batch" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
	}
	switch {
	case contentList:
		body, err = c.requestContentList(ctx, in)
	case c.protocol == "file":
		body, err = c.parseFile(ctx, in)
	default:
		body, err = c.parseTask(ctx, in)
	}
	if err != nil {
		return nil, err
	}
	defer body.Close()
	// ZIP 的目录在文件末尾。用临时文件提供随机访问，避免在内存中保留整份图片归档。
	f, err := os.CreateTemp("", "mineru-*.zip")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	var source io.Reader = body
	if contentList {
		source = http.MaxBytesReader(nil, body, 100<<20)
	}
	size, err := io.Copy(f, source)
	if err != nil {
		return nil, err
	}
	archive, err := zip.NewReader(f, size)
	if err != nil {
		return nil, fmt.Errorf("mineru: open result: %w", err)
	}
	if contentList {
		return c.contentList(ctx, archive)
	}
	return Convert(ctx, archive, in.SaveAsset, c.limits)
}

func (c *Client) parseFile(ctx context.Context, in extractor.Input) (io.ReadCloser, error) {
	resp, err := c.ParseFile(ctx, in.Filename, in.Reader, FileOptions{Options: c.options})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	var status FileStatus
	err = json.NewDecoder(resp.Body).Decode(&status)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	for {
		switch status.Status {
		case StatusCompleted:
			return c.FileResult(ctx, status.RequestID)
		case StatusPrepared, StatusSubmitting, StatusWaitingFile, StatusPending, StatusRunning:
			if err := c.wait(ctx); err != nil {
				return nil, err
			}
			next, err := c.FileStatus(ctx, status.RequestID)
			if err != nil {
				return nil, err
			}
			status = *next
		default:
			if status.Error != nil {
				return nil, status.Error
			}
			return nil, fmt.Errorf("mineru: file request %s: %s", status.RequestID, status.Status)
		}
	}
}

func (c *Client) parseTask(ctx context.Context, in extractor.Input) (io.ReadCloser, error) {
	t, err := c.submitFile(ctx, in)
	if err != nil {
		return nil, err
	}
	result, err := c.WaitTask(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("mineru: wait for %s: %w", t.ID, err)
	}
	if result.Error != nil {
		return nil, result.Error
	}
	if len(result.Files) != 1 || result.Files[0].ID != t.Files[0].ID {
		return nil, fmt.Errorf("mineru: unexpected files in task %s", t.ID)
	}
	file := result.Files[0]
	if file.Error != nil {
		return nil, file.Error
	}
	if file.Status != StatusCompleted || file.ResultURL == "" {
		return nil, fmt.Errorf("mineru: task %s has no result (%s)", t.ID, file.Status)
	}
	return c.Download(ctx, file.ResultURL)
}

// submitFile 只在原件大小未知时暂存，上传完成即可释放。
func (c *Client) submitFile(ctx context.Context, in extractor.Input) (*Task, error) {
	if in.Size <= 0 {
		size, err := readerSize(in.Reader)
		if err != nil {
			return nil, err
		}
		in.Size = size
	}
	if in.Size < 0 {
		f, err := os.CreateTemp("", "mineru-input-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		in.Size, err = io.Copy(f, in.Reader)
		if err != nil {
			return nil, err
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		in.Reader = f
	}
	return c.createAndUpload(ctx, in)
}

func (c *Client) createAndUpload(ctx context.Context, in extractor.Input) (*Task, error) {
	t, err := c.CreateTask(ctx, []File{{Name: in.Filename, Bytes: in.Size}}, c.options)
	if err != nil {
		return nil, err
	}
	if len(t.Files) != 1 {
		return nil, fmt.Errorf("mineru: task %s expected one file", t.ID)
	}
	file := t.Files[0]
	if file.Status == StatusWaitingFile {
		link := file.Upload
		if link == nil || link.URL == "" {
			return nil, fmt.Errorf("mineru: missing upload URL for file %s in task %s", file.ID, t.ID)
		}
		if err := c.upload(ctx, *link, in.Reader, in.Size); err != nil {
			return nil, fmt.Errorf("mineru: upload %s: %w", t.ID, err)
		}
	}
	return t, nil
}

func readerSize(r io.Reader) (int64, error) {
	if sized, ok := r.(interface{ Len() int }); ok {
		return int64(sized.Len()), nil
	}
	s, ok := r.(io.Seeker)
	if !ok {
		return -1, nil
	}
	start, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return -1, nil
	}
	end, err := s.Seek(0, io.SeekEnd)
	if err != nil {
		return -1, nil
	}
	_, err = s.Seek(start, io.SeekStart)
	return end - start, err
}
