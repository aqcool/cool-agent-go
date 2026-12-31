package docbolt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Error 保留服务端错误码和 HTTP 状态。
type Error struct {
	StatusCode int    `json:"-" desc:"HTTP 状态码"`
	Code       string `json:"code" desc:"错误码"`
	Message    string `json:"message" desc:"错误消息"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("docbolt: HTTP %d %s: %s", e.StatusCode, e.Code, e.Message)
}

func (c *Client) request(ctx context.Context, method, path string, q url.Values, contentType string, body io.Reader) (*http.Response, error) {
	// net/http 会关闭请求体，传入的原件仍归调用方所有。
	if _, ok := body.(io.ReadCloser); ok {
		body = io.NopCloser(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, body)
	if err != nil {
		return nil, err
	}
	req.URL.RawQuery = q.Encode()
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	var env struct {
		Error Error `json:"error"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if json.Unmarshal(data, &env) != nil || env.Error.Message == "" {
		env.Error.Message = strings.TrimSpace(string(data))
	}
	env.Error.StatusCode = resp.StatusCode
	return nil, &env.Error
}

func (c *Client) decode(ctx context.Context, method, path string, q url.Values, contentType string, body io.Reader, out any) error {
	resp, err := c.request(ctx, method, path, q, contentType, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) probe(ctx context.Context, path string) error {
	resp, err := c.request(ctx, http.MethodGet, path, nil, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}
