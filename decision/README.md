# 决策模型

使用 `decision.Decider` 可以针对同一份证据提出多个相互独立的问题。命题判断（predicate）返回命题为真的概率，选择（choice）返回选中的选项 ID，评分（score）按照有序等级对证据打分。证据、阈值和后续操作均由调用方决定。

## 选择后端

- `decision/systemone` 使用 System One 协议连接 Jev 和兼容的 Laya 服务器。在 `systemone.Config.BaseURL` 中填写 API 根地址，不要包含 `/v1/systemone`。按服务器要求配置密钥和模型；如果本地 Laya 部署已提供默认值，则可以省略这些配置。
  默认 HTTP 请求超时为 30 秒，可通过 `systemone.Config.Timeout` 修改。如果上下文的截止时间更早，或 `HTTPClient.Timeout` 更短，仍以更早到达的限制为准。
- `decision/gemini` 调用 [Gemini Decisions REST API](https://aistudio.google.com/docs/decisions-api)。
  使用 `gemini.New("gemini-decision-1", apiKey, nil)` 创建客户端，然后将同一个 `decision.Request` 传给它。Gemini 以序列化文本的形式接收 JSON 证据，三种问题均返回置信度。如果整个请求批次被拦截，或响应不完整，调用将失败。
- `model/openai/sdkv3/decisions` 通过现有的 SDK v3 模块（需要 Go 1.25 或更高版本）调用官方的 [OpenAI Decisions API][api]。
  设置 `OPENAI_API_KEY`，并按需设置 `OPENAI_BASE_URL`，也可以向 `decisions.New` 传入 OpenAI SDK 选项。SDK 会在基础 URL 后追加 `decisions`；基础 URL 通常以 `/v1` 结尾。

[最小示例](../model/openai/sdkv3/examples/decisions/main.go)只切换后端配置。配置好目标端点所需的凭据后，在 `model/openai/sdkv3` 下运行：

```sh
go run ./examples/decisions -backend openai -model gpt-6-luna
go run ./examples/decisions -backend systemone -model "$SYSTEMONE_MODEL"
```

运行第二条命令时，请设置 `SYSTEMONE_BASE_URL`，并按需设置 `SYSTEMONE_API_KEY` 和 `SYSTEMONE_MODEL`。也可以运行以下测试，把同一个请求发送给返回确定性结果的本地服务器，无需凭据：

```sh
go test ./decisions -run '^TestDecideAcrossBackends$' -v
```

## 解读响应

- 在 `Input.Text` 和 `Input.JSON` 中任选其一。JSON 证据必须是一个对象或由对象组成的数组。发送给 OpenAI 时，它作为原生的 `input_json` 内容项传递；发送给 System One 时，它作为结构化的 `state` 传递。
- 按问题 ID 从 `Response.Answers` 中读取答案。对于命题判断，状态为 `Answered` 且概率为零也是有效结果。OpenAI 明确拒答时，状态为 `Refused`；如果某个问题的答案未返回，则为 `Unavailable`。同一响应中的其他有效答案仍可使用。System One 客户端要求响应完整且与请求匹配，因此缺少任何答案都会导致调用失败。
- 评分等级从零开始，最终得分可以是小数。选择和评分的概率分布都以请求中提供的选项 ID 为键。置信度的含义由各服务商定义，应针对每个后端分别评估阈值。未报告的用量和截断字段会保持未设置。Laya 特有的路由和置信度门控标注不属于通用契约。
- OpenAI 适配器保留服务端报告的得分和各选项的概率。如果未报告任何概率，`Answer.Probabilities` 为 nil。如果只报告了部分概率，缺失条目与显式报告为零的条目不同。适配器会验证各项数值，但不会检查概率总和是否为 1，也不会检查报告得分是否等于根据这些概率计算的加权平均值。
- 请求无效、传输失败或答案与请求不匹配时，调用都会失败。请根据应用需求为上下文设置适当的截止时间。

[api]: https://developers.openai.com/api/reference/go/resources/decisions/methods/create
