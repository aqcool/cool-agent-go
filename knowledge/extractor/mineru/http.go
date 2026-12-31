package mineru

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Error 保存请求错误或任务中的单文件错误。
type Error struct {
	StatusCode int    `json:"-" desc:"HTTP 状态码"`
	Code       string `json:"code" desc:"错误码"`
	Message    string `json:"message" desc:"错误消息"`
	Param      string `json:"param,omitempty" desc:"参数位置"`
}

func (e *Error) Error() string { return fmt.Sprintf("mineru: %s: %s", e.Code, e.Message) }

func (c *Client) request(ctx context.Context, method, target string, body io.Reader, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return c.do(req)
}

// 只复制一次客户端，保留调用方的传输配置和重定向策略。
func (c *Client) initHTTP() {
	c.base, c.endpointErr = url.Parse(c.endpoint)
	client := *c.httpClient
	redirect := client.CheckRedirect
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if err := c.prepare(next); err != nil {
			return err
		}
		if redirect != nil {
			return redirect(next, via)
		}
		if len(via) >= 10 {
			return fmt.Errorf("mineru: too many redirects")
		}
		return nil
	}
	c.httpClient = &client
}

// 签名链接可能跨域，初始请求和每次重定向都需要检查目标。
func (c *Client) prepare(r *http.Request) error {
	if c.endpointErr != nil {
		return c.endpointErr
	}
	if r.URL.User != nil || r.URL.Hostname() == "" || (r.URL.Scheme != "https" && r.URL.Scheme != "http") {
		return fmt.Errorf("mineru: invalid HTTP endpoint")
	}
	if c.apiKey == "" {
		return nil
	}
	token := "Bearer " + c.apiKey
	if r.URL.Scheme == c.base.Scheme && strings.EqualFold(r.URL.Host, c.base.Host) {
		r.Header.Set("Authorization", token)
	} else if r.Header.Get("Authorization") == token {
		r.Header.Del("Authorization")
	}
	return nil
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	if err := c.prepare(req); err != nil {
		return nil, err
	}
	// #nosec G704 -- 地址由可信的 MinerU 服务或 SDK 调用方指定，允许跨域签名链接。宿主可用 WithHTTPClient 限制出站网络。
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
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if json.Unmarshal(b, &env) != nil || env.Error.Message == "" {
		env.Error.Code = resp.Status
		env.Error.Message = strings.TrimSpace(string(b))
	}
	env.Error.StatusCode = resp.StatusCode
	return nil, &env.Error
}

func (c *Client) getRaw(ctx context.Context, path string) (json.RawMessage, error) {
	var data json.RawMessage
	err := c.getJSON(ctx, path, &data)
	return data, err
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	resp, err := c.request(ctx, http.MethodGet, c.endpoint+"/v1/"+path, nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}
