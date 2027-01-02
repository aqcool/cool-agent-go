# 音视频解析器

这个独立模块直接依赖[cool-media-go](https://github.com/aqcool/cool-media-go)，使用 Go 1.27.4 或更高版本。根模块仍使用 Go 1.21。运行时无需 FFmpeg。模型调用和鉴权由宿主提供。

## 注册

[可运行的 Hook 示例](../../../examples/knowledge/features/media/README.md) 演示注册方如何用专用 ASR 获取分段时间，再用本库的 `model.Model` 描述 JPEG。注册时只绑定函数，解析时才调用模型。回调可以捕获宿主创建的客户端和提示词，不需要在 Source 或 Worker 任务里传递模型配置。

在消费端注册解析器，沿用现有的原件读取、分块和写入流程。开发时让宿主引用本地工作区的根模块和本模块，并使用支持独立音频的 `cool-media-go` 版本。

```go
import (
    "context"
    "io"

    "github.com/aqcool/cool-agent-go/knowledge"
    "github.com/aqcool/cool-agent-go/knowledge/chunking"
    "github.com/aqcool/cool-agent-go/knowledge/extractor"
    "github.com/aqcool/cool-agent-go/knowledge/extractor/media"
)

func mediaOption(
    recognize func(context.Context, io.Reader) ([]extractor.Block, error),
    describe func(context.Context, io.Reader) (string, error),
) knowledge.Option {
    parser := media.Parser{RecognizeAudio: recognize, DescribeFrame: describe}
    return knowledge.WithParsers([]knowledge.ParserBinding{
        {Key: "media", Parser: parser, Chunker: chunking.Auto{}},
    })
}
```

将这个绑定加入实例的解析器数组。Source 的 `Select` 对已校验的音视频原件返回 `"media"`。可用 `extractor.Supports(parser, ".mp4")` 初筛扩展名。解析器按内容识别 MP4、MOV、M4A、M4V、MKV、WebM、AVI、WAV、MP3、FLAC、AAC、Ogg 和 Opus，实际支持范围取决于容器和编码。独立音频文件和 AVI 最大为 256 MiB，AVI 视频限无 B 帧的 H.264。原件仍由 `WithOriginalOpener` 按 URI 打开，调用方负责校验访问权限。

## 模型输入和时间

- 至少提供一个回调。单份文档内按顺序调用，多个任务可并发。回调应在返回前读完输入并响应取消。
- `RecognizeAudio` 接收最长 5 分钟的单声道、16 kHz、PCM16 WAV。回调的 `io.Reader` 是 `*media.AudioSegment`，可重复读取，`StartMS` 为原件内的起点，`DurationMS` 为向上取整的毫秒时长。返回 `BlockTranscript` 或 `BlockAudioEvent`，静音可返回空切片。用 `Locations` 中的 `StartMS`/`EndMS` 给出相对本段的毫秒区间，零起点也要显式填写。解析器自动加上片段起点。声音事件用 `Label` 表示，转写用 `Speaker`、`Language` 和 `Confidence` 保存常用字段，其余扩展放在 `Metadata`。
- `DescribeFrame` 接收 JPEG，返回画面描述。默认每 30 秒在窗口中点附近抽一帧，记录实际显示时间。提供 `Input.SaveAsset` 时会保存为 `frames/<毫秒>.jpg`，并记录返回的 URI。每个关键帧是独立 `BlockKeyframe`，带自己的时间 `Locations`、描述 `Text` 和 `URI`。
- 解析结果在 `Document.Media` 写入原件时长、显示尺寸、音视频编码、采样率和声道数，显示尺寸已按画面旋转校正；场景、关键帧、转写和声音事件都保留为独立块，后续分块通过 `Locations[].BlockID` 回溯。
- `DetectScenes` 默认关闭。开启后检测硬切，按最短镜头调整抽帧间隔，最短 1 秒。每个场景的每个 30 秒窗口最多描述一帧。短于 1 秒的镜头可能未采到画面。没有切换时仍按默认规则采样。
- 原件写入本次调用的私有临时文件，解析结束后移除。默认上限为 4 GiB 和 4 小时，使用 `MaxBytes` 和 `MaxDuration` 调整。模型或保存回调失败时整次解析返回错误。已写入的资源由宿主管理。

## 测试

在本目录运行 `go test ./...`。测试素材来自 [cool-media-go 的合成样本](https://github.com/aqcool/cool-media-go/tree/v0.2.1/testdata)，通过模拟模型回调验证时间、资源和分块定位，无需模型凭据。
