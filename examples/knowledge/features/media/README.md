# 用 Hook 接入语音识别和画面描述

[mediaBinding](main.go) 在注册时把两个回调交给 [media.Parser](../../../../knowledge/extractor/media/README.md)。只有解析到相应轨道时才调用模型。两个回调可以单独配置，也可以一起用。

| Hook | 示例中的调用 | 返回值 |
|---|---|---|
| `RecognizeAudio` | 把 WAV 发给兼容 OpenAI 的转录接口，要求 `verbose_json` 和分段时间 | `[]extractor.Block`，时间为相对本段起点的毫秒数 |
| `DescribeFrame` | 用 `AddImageData` 附加 JPEG，通过 `model.Model.GenerateContent` 获取描述 | 画面文字描述 |

在消费端把绑定加入现有的解析器数组。Source 对音视频原件选择 `media`。模型客户端留在消费端，任务只传递原件引用等信息。

```go
// vision 是宿主创建的 model.Model 实例。
binding := mediaBinding("whisper-1", vision)
opt := knowledge.WithParsers([]knowledge.ParserBinding{binding})
```

换用其他 ASR 时只需替换 `RecognizeAudio` 函数体。示例将服务返回的秒数转换成毫秒，原件偏移由解析器统一加上。静音可以返回空数组。只有全文、没有分段时间时，示例返回错误，避免生成虚假的逐句时间。

## 本地运行

进入本目录，使用 Go 1.27.4 或更高版本。运行以下测试会用本地 HTTP 服务检查真实样本的请求和分块结果，无需密钥。

```sh
go test ./...
```

命令行示例直接运行同一个绑定的解析和分块步骤，向标准输出写入 JSON。它不会创建队列或写入数据库。

实际运行会将音频片段和采样画面发送给所配置的模型服务。请使用允许发送的文件，配置 `OPENAI_API_KEY` 和可选的 `OPENAI_BASE_URL`。将 `VISION_MODEL` 设为支持图片输入的 Chat 模型名称。

```sh
go run . -asr whisper-1 -vision "$VISION_MODEL" /path/to/video.mp4
go run . -asr whisper-1 /path/to/audio.m4a
go run . -vision "$VISION_MODEL" /path/to/video.webm
```
