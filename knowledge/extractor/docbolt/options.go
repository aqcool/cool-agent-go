package docbolt

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Option 配置 DocBolt 客户端。
type Option func(*Client)

// WithEndpoint 指定服务根地址，保留反向代理路径前缀。
func WithEndpoint(endpoint string) Option {
	return func(c *Client) { c.endpoint = strings.TrimRight(endpoint, "/") }
}

// WithHTTPClient 指定发送请求的客户端。
func WithHTTPClient(client *http.Client) Option {
	return func(c *Client) { c.httpClient = client }
}

// WithTimeout 设置单次请求超时，0 表示不限制。
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.timeout = &d }
}

// WithFormats 覆盖对外声明的文件扩展名。
func WithFormats(formats []string) Option {
	return func(c *Client) { c.formats = slices.Clone(formats) }
}

// WithParseOptions 配置统一布局解析。原生 OCR 和导出接口仍使用各自的请求参数。
func WithParseOptions(o ParseOptions) Option {
	return func(c *Client) { c.parseOptions = o }
}

// ParseOptions configures layout parsing. Parse always requests layout and
// aggregates paragraphs unless Text is false. Mode defaults to auto for PDFs.
type ParseOptions struct {
	Options
	Mode       string `desc:"PDF 文字处理模式"`
	DPI        int    `desc:"PDF 渲染分辨率"`
	Autorotate bool   `desc:"PDF 自动校正方向"`
}

// Options 控制图像识别。指针留空时沿用服务端默认值。
type Options struct {
	Layout       bool   `desc:"版面检测"`
	ReadingOrder bool   `desc:"阅读顺序"`
	Blocks       bool   `desc:"段落聚合"`
	Words        bool   `desc:"返回单词及坐标"`
	Tables       *bool  `desc:"表格识别"`
	Formulas     *bool  `desc:"公式识别"`
	Text         *bool  `desc:"文字识别"`
	RouteTable   string `desc:"表格识别后端"`
	RouteFormula string `desc:"公式识别后端"`
	VLMMode      string `desc:"视觉模型模式"`
	VLMPrompt    string `desc:"视觉模型提示词"`
}

// PDFOptions 在通用识别参数上增加 PDF 渲染和导出选项。
type PDFOptions struct {
	Options
	Mode           string `desc:"PDF 文字处理模式"`
	DPI            int    `desc:"渲染分辨率"`
	Autorotate     bool   `desc:"自动校正方向"`
	Images         bool   `desc:"返回页面图像"`
	Format         string `desc:"页面图像格式"`
	Quality        int    `desc:"图像质量"`
	MaxSide        int    `desc:"图像最大边长"`
	Lossless       *bool  `desc:"无损编码"`
	PNGCompression *int   `desc:"PNG 压缩级别"`
	Markdown       bool   `desc:"导出 Markdown"`
	AsPages        bool   `desc:"按页导出 Markdown"`
}

func (o Options) query() url.Values {
	q := url.Values{}
	if o.Layout {
		q.Set("layout", "1")
	}
	if o.ReadingOrder {
		q.Set("reading_order", "1")
	}
	if o.Blocks {
		q.Set("as_blocks", "1")
	}
	if o.Words {
		q.Set("words", "1")
	}
	if o.Tables != nil {
		q.Set("tables", strconv.FormatBool(*o.Tables))
	}
	if o.Formulas != nil {
		q.Set("formulas", strconv.FormatBool(*o.Formulas))
	}
	if o.Text != nil {
		q.Set("text", strconv.FormatBool(*o.Text))
	}
	if o.RouteTable != "" {
		q.Set("route_table", o.RouteTable)
	}
	if o.RouteFormula != "" {
		q.Set("route_formula", o.RouteFormula)
	}
	if o.VLMMode != "" {
		q.Set("vlm_mode", o.VLMMode)
	}
	if o.VLMPrompt != "" {
		q.Set("vlm_prompt", o.VLMPrompt)
	}
	return q
}

func (o PDFOptions) query() url.Values {
	q := o.Options.query()
	if o.Mode != "" {
		q.Set("mode", o.Mode)
	}
	if o.Format != "" {
		q.Set("format", o.Format)
	}
	if o.DPI != 0 {
		q.Set("dpi", strconv.Itoa(o.DPI))
	}
	if o.Quality != 0 {
		q.Set("quality", strconv.Itoa(o.Quality))
	}
	if o.MaxSide != 0 {
		q.Set("max_side", strconv.Itoa(o.MaxSide))
	}
	if o.Images {
		q.Set("images", "inline")
	}
	if o.Lossless != nil {
		q.Set("lossless", strconv.FormatBool(*o.Lossless))
	}
	if o.PNGCompression != nil {
		q.Set("png_compression", strconv.Itoa(*o.PNGCompression))
	}
	if o.Autorotate {
		q.Set("autorotate", "1")
	}
	if o.Markdown {
		q.Set("markdown", "1")
	}
	if o.AsPages {
		q.Set("as_pages", "1")
	}
	return q
}
