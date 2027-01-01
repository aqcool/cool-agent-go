package mineru

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
)

// FileOptions 是独立 file-parse 服务的请求参数。
type FileOptions struct {
	Options
	RequestID   string `desc:"断线后用于查询的请求 ID"`
	WaitTimeout *int   `desc:"等待秒数，0 表示立即返回状态"`
}

// FileStatus 描述同步服务的请求进度，任务未提交时可能没有 TaskID。
type FileStatus struct {
	RequestID     string   `json:"request_id" desc:"请求 ID"`
	TaskID        string   `json:"task_id" desc:"任务 ID"`
	Status        string   `json:"status" desc:"处理状态"`
	StatusURL     string   `json:"status_url" desc:"查询地址"`
	ResultURL     string   `json:"result_url" desc:"结果地址"`
	OutputFormats []string `json:"output_formats" desc:"导出格式"`
	Error         *Error   `json:"error" desc:"解析错误"`
}

// ParseFile 直传单文件，返回原生附件或 HTTP 202 的状态 JSON。调用方负责关闭 Body。
func (c *Client) ParseFile(ctx context.Context, filename string, r io.Reader, o FileOptions) (*http.Response, error) {
	fields := url.Values{}
	if o.RequestID != "" {
		fields.Set("request_id", o.RequestID)
	}
	if o.Tier != "" {
		fields.Set("tier", o.Tier)
	}
	if o.OCRMode != "" {
		fields.Set("ocr_mode", o.OCRMode)
	}
	if o.PageRange != "" {
		fields.Set("page_range", o.PageRange)
	}
	if o.WaitTimeout != nil {
		fields.Set("wait_timeout", strconv.Itoa(*o.WaitTimeout))
	}
	for _, format := range o.OutputFormats {
		fields.Add("output_formats", format)
	}
	return c.postFile(ctx, "/v1/file_parse", "file", filename, r, fields)
}

func (c *Client) postFile(ctx context.Context, path, field, filename string, r io.Reader, fields url.Values) (*http.Response, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for key, values := range fields {
		for _, v := range values {
			if err := w.WriteField(key, v); err != nil {
				return nil, err
			}
		}
	}
	if _, err := w.CreateFormFile(field, filename); err != nil {
		return nil, err
	}
	split := buf.Len()
	if err := w.Close(); err != nil {
		return nil, err
	}
	body := io.MultiReader(bytes.NewReader(buf.Bytes()[:split]), r, bytes.NewReader(buf.Bytes()[split:]))
	return c.request(ctx, http.MethodPost, c.endpoint+path, body, map[string]string{"Content-Type": w.FormDataContentType()})
}

// FileStatus 查询单文件请求，支持使用提交前指定的请求 ID 恢复。
func (c *Client) FileStatus(ctx context.Context, id string) (*FileStatus, error) {
	var status FileStatus
	if err := c.getJSON(ctx, "file_parse/"+url.PathEscape(id), &status); err != nil {
		return nil, err
	}
	return &status, nil
}

// FileResult 返回单文件服务的原始附件。调用方负责关闭返回流。
func (c *Client) FileResult(ctx context.Context, id string) (io.ReadCloser, error) {
	return c.Download(ctx, c.endpoint+"/v1/file_parse/"+url.PathEscape(id)+"/result")
}
