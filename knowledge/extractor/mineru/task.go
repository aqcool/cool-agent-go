package mineru

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// MinerU 任务、文件和单文件服务使用的状态值。
const (
	StatusPrepared          = "prepared"
	StatusSubmitting        = "submitting"
	StatusWaitingFile       = "waiting-file"
	StatusPending           = "pending"
	StatusRunning           = "running"
	StatusCompleted         = "completed"
	StatusPartial           = "partial"
	StatusFailed            = "failed"
	StatusCanceled          = "canceled"
	StatusSubmissionUnknown = "submission_unknown"
)

// Options 是 Tasks 和 file-parse 共用的原生解析参数。
type Options struct {
	Tier          string   `json:"tier,omitempty" desc:"解析档位"`
	OCRMode       string   `json:"ocr_mode,omitempty" desc:"文字识别模式"`
	PageRange     string   `json:"page_range,omitempty" desc:"PDF 页范围"`
	OutputFormats []string `json:"output_formats,omitempty" desc:"导出格式"`
}

// File 是待解析文件，上传时提供 Bytes，远程文件提供 URL。
type File struct {
	Name      string `json:"file_name" desc:"含扩展名的文件名"`
	Bytes     int64  `json:"bytes,omitempty" desc:"文件字节数"`
	URL       string `json:"url,omitempty" desc:"远程原件地址"`
	SHA256Sum string `json:"sha256sum,omitempty" desc:"文件摘要"`
	PageRange string `json:"page_range,omitempty" desc:"单文件页范围"`
}

// UploadLink 描述当前文件需要的上传操作。
type UploadLink struct {
	URL       string            `json:"url" desc:"上传地址"`
	Headers   map[string]string `json:"headers" desc:"上传请求头"`
	ExpiresAt int64             `json:"expires_at" desc:"过期时间戳"`
}

// TaskFile 保存单个文件的状态，已完成的文件可以独立下载。
type TaskFile struct {
	ID        string          `json:"file_id" desc:"文件 ID"`
	Name      string          `json:"file_name" desc:"文件名"`
	Status    string          `json:"status" desc:"文件状态"`
	Bytes     int64           `json:"bytes,omitempty" desc:"文件字节数"`
	URL       string          `json:"url,omitempty" desc:"原件地址"`
	Upload    *UploadLink     `json:"upload,omitempty" desc:"待执行的上传操作"`
	Parse     json.RawMessage `json:"parse,omitempty" desc:"实际解析参数及耗时"`
	ResultURL string          `json:"result_url,omitempty" desc:"解析产物下载地址"`
	Error     *Error          `json:"error,omitempty" desc:"文件错误"`
}

// Task 是一次完整的任务快照。批量任务可能部分成功，需逐个检查 Files。
type Task struct {
	ID            string   `json:"task_id" desc:"任务 ID"`
	Status        string   `json:"status" desc:"任务状态"`
	CreatedAt     string   `json:"created_at,omitempty" desc:"创建时间"`
	StartedAt     string   `json:"started_at,omitempty" desc:"开始时间"`
	FinishedAt    string   `json:"finished_at,omitempty" desc:"结束时间"`
	OutputFormats []string `json:"output_formats,omitempty" desc:"导出格式"`
	Progress      struct {
		Completed int `json:"completed" desc:"完成数"`
		Failed    int `json:"failed" desc:"失败数"`
		Total     int `json:"total" desc:"文件总数"`
	} `json:"progress" desc:"任务进度"`
	Files []TaskFile `json:"files" desc:"文件列表"`
	Error *Error     `json:"error,omitempty" desc:"任务错误"`
}

// CreateTask 提交文件清单。仅对返回 Upload 的文件上传原件。
func (c *Client) CreateTask(ctx context.Context, files []File, o Options) (*Task, error) {
	data, err := json.Marshal(struct {
		Options
		Files []File `json:"files"`
	}{o, files})
	if err != nil {
		return nil, err
	}
	return c.task(ctx, http.MethodPost, "", bytes.NewReader(data))
}

// Upload 把原件发给服务指定的地址，不重新编码文件。
func (c *Client) Upload(ctx context.Context, link UploadLink, r io.Reader) error {
	size, err := readerSize(r)
	if err != nil {
		return err
	}
	return c.upload(ctx, link, r, size)
}

func (c *Client) upload(ctx context.Context, link UploadLink, r io.Reader, size int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, link.URL, io.NopCloser(r))
	if err != nil {
		return err
	}
	if size > 0 {
		req.ContentLength = size
	}
	for k, v := range link.Headers {
		req.Header.Set(k, v)
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}

// GetTask 获取任务及所有文件的最新状态。
func (c *Client) GetTask(ctx context.Context, id string) (*Task, error) {
	return c.task(ctx, http.MethodGet, "/"+url.PathEscape(id), nil)
}

// CancelTask 取消尚未完成的文件，保留已完成的结果。
func (c *Client) CancelTask(ctx context.Context, id string) (*Task, error) {
	return c.task(ctx, http.MethodPost, "/"+url.PathEscape(id)+"/cancel", nil)
}

func (c *Client) task(ctx context.Context, method, path string, r io.Reader) (*Task, error) {
	resp, err := c.request(ctx, method, c.endpoint+"/v1/tasks"+path, r, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var t Task
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return nil, err
	}
	if t.ID == "" {
		return nil, fmt.Errorf("mineru: missing task_id")
	}
	return &t, nil
}

// WaitTask 等到任务结束。失败、部分成功及取消也返回完整快照。取消 ctx 仅停止等待。
func (c *Client) WaitTask(ctx context.Context, id string) (*Task, error) {
	for {
		t, err := c.GetTask(ctx, id)
		if err != nil {
			return nil, err
		}
		switch t.Status {
		case StatusCompleted, StatusPartial, StatusFailed, StatusCanceled:
			return t, nil
		case StatusWaitingFile, StatusPending, StatusRunning:
			if err := c.wait(ctx); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("mineru: unknown task status %q", t.Status)
		}
	}
}

func (c *Client) wait(ctx context.Context) error {
	timer := time.NewTimer(c.interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
