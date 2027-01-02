# 音视频 Extractor 设计

[media.Parser](extractor/media/README.md) 已接入 cool-media-go。消费端可以注册语音识别和画面描述回调，运行时无需 FFmpeg。参见[模型接入示例](../examples/knowledge/features/media/README.md)。

## 1. 接入方式

沿用 [extractor.Parser](extractor/extractor.go) 和 [ParserBinding](dispatch.go)。下例的两个函数由宿主提供。

```go
parser := media.Parser{
    RecognizeAudio: recognizeAudio,
    DescribeFrame:  describeFrame,
}

opt := knowledge.WithParsers([]knowledge.ParserBinding{
    {Key: "media", Parser: parser, Chunker: chunking.Auto{}},
})
```

Source 的 [ParserSelector](source/original.go) 选择已注册的 `media`。消费端在同一次 [HandleTask](ingest.go) 中打开原件，调用 `Parse`，再分块、保存布局、写库和索引。解析器不访问 Store，不投递任务。已有带时间戳结果的外部服务也可以直接实现 `extractor.Parser`，跳过本地媒体处理。

`Auto` 根据实际输出选择分块方式。有场景或关键帧时按视频处理，只有转录和声音事件时按音频处理。需要分别设置窗口时，可将同一解析器用两个键注册，分别绑定 `chunking.Audio` 和 `chunking.Video`。选择器负责选键。

## 2. 最小接口

`media.Parser` 使用值接收者实现 `Parse` 和 `SupportedFormats`。配置在注册后只读，每次调用独立处理一份原件。

```go
type Parser struct {
    RecognizeAudio func(context.Context, io.Reader) ([]extractor.Block, error)
    DescribeFrame  func(context.Context, io.Reader) (string, error)
    DetectScenes   bool
    MaxBytes       int64
    MaxDuration    time.Duration
}
```

- `RecognizeAudio` 消费一段 16 kHz 单声道 PCM16 WAV，返回相对该段起点的转录和可选声音事件。宿主负责模型调用、鉴权及适配。仅返回全文的 ASR 无法提供逐句定位，可用一个覆盖实际识别区间的块，禁止按字数猜时间。
- `DescribeFrame` 消费一张 JPEG，返回画面描述。回调只描述画面，避免在分块时重复加入语音。
- 两个回调按需注入，至少配置一个。未配置的能力跳过，已配置的能力调用失败则中止。回调在返回前消费流，不关闭或保留流，支持并发任务并响应取消。每次解析内部顺序执行。
- `SupportedFormats` 返回带点的小写扩展名副本。音频候选为 `.m4a`、`.wav`、`.mp3`、`.flac`、`.aac`、`.ogg`、`.opus`，视频候选为 `.mp4`、`.mov`、`.mkv`、`.webm`、`.m4v`、`.avi`。仅配置画面描述时只声明视频候选。最终以探测到的轨道和可用回调为准。

## 3. 一份原件的处理

1. **探测。** 解析器将原件限量复制到私有临时文件，调用 cool-media-go 读取容器、轨道和时长。文件扩展名仅用于初筛。
2. **识别音频。** 每片最多 5 分钟。解析器校验识别结果中的时间区间，再加上片段在原件上的起点。例如片段起于 300000 ms，局部区间 [1200, 3200) 写为 [301200, 303200)。
3. **提取画面。** 默认每 30 秒采样，按实际显示时间标记关键帧。`DetectScenes` 默认关闭。开启时根据硬切划分场景，最小采样间隔为 1 秒，短于 1 秒的镜头可能没有采样帧。
4. **返回布局。** 按时间稳定排序，分配文档内唯一且可重复生成的块 ID。只返回原始证据。[chunking.Video](chunking/media.go) 按时间交集融合场景、关键帧、转录和声音事件，场景之外的片段按窗口聚合。显式场景会整块保留，长镜头较多时建议关闭场景检测。

## 4. 输出契约

复用 [extractor.Block](extractor/block.go)。所有时间均为原件上的毫秒半开区间，满足 `0 <= StartMS < EndMS <= 原件时长`，显式保留零起点；时间字段位于 `Block.Locations` 的 `location.Span` 中。`extractor.Document.Media` 保存原件级时长、显示尺寸、旋转、编码、采样率和声道数。

| 类型 | 内容与定位 |
|---|---|
| `BlockTranscript` | `Text` 是原始语句，使用 `Speaker`、`Language`、`Confidence` 保存常用字段，其余扩展放入 `Metadata`。分片内的说话人编号应加分片前缀，除非模型已保证全局一致。 |
| `BlockAudioEvent` | `Text` 或 `Label` 提供声音事件名称。 |
| `BlockVideoScene` | 明确的场景区间，`Text` 可空。无需把场景内的语句再复制一遍。 |
| `BlockKeyframe` | `Text` 是画面描述，`Locations` 定位为 [t, t+1) ms。提供 `Input.SaveAsset` 时保存 JPEG，将持久地址写入 `URI`。未提供时保留描述和时间。 |

完整布局示例见[音视频分块文档](../docs/mkdocs/zh/knowledge/source.md#表格音频和视频分块)。Knowledge 已负责保存 `layout.json`，无需再定义一份媒体清单。

## 5. 限制与验收

- 默认限制为 4 GiB 和 4 小时，可通过 `MaxBytes` 和 `MaxDuration` 调整。若提供了原件大小，实际字节数必须与其一致。
- 原件流由调用方关闭。解析器在成功、失败和取消时清理自己的临时文件。保存帧时使用相对名称，已写入资产的覆盖或清理由宿主负责。
- 纯音频可只配识别，无声视频可只配画面描述。两条轨道都无法处理、时间越界、没有可检索文字或事件时返回错误。只有场景边界不算有效结果。
- 单测用假回调验证零起点、分片偏移、音轨延迟、跨场景语句、静音及错误取消。集成测试用短媒体验证临时文件回收、帧保存和 `Parser → Auto → Locations`，不需要模型凭据。

## 6. 参考实现与取舍（历史记录）

- 本机 `cool-platform` 的 MindCore（`fe75058e`），见 `app/mindcore/internal/infra/parser/ffmpeg.go` 的 `Prepare`、`prepareVideoScenes` 及 `internal/data/knowledge_media_ingestion.go` 的 `mergeMediaShardSegments`、`fuseVideoSemanticSegments`。采用轨道探测、标准化音频和原件时间校正。场景融合沿用本库分块层。首版不做重叠分片去重、预览转码或阶段缓存。
- 港大 HKUDS VideoRAG 的[视频采样](https://github.com/HKUDS/VideoRAG/blob/6dae35a4cf839d87de5e35500d1296635608edd2/VideoRAG-algorithm/videorag/_videoutil/split.py#L25-L46)、[转录](https://github.com/HKUDS/VideoRAG/blob/6dae35a4cf839d87de5e35500d1296635608edd2/VideoRAG-algorithm/videorag/_videoutil/asr.py#L8-L30)和[画面描述](https://github.com/HKUDS/VideoRAG/blob/6dae35a4cf839d87de5e35500d1296635608edd2/VideoRAG-algorithm/videorag/_videoutil/caption.py#L17-L54)。借鉴采样时间和片段关联。首版每个采样区间只取一帧，不绑定其模型，也不在解析时执行检索。

## 7. 纯 Go 替代 FFmpeg 的验证（历史记录）

以下保留选型时的验证记录。现有支持范围以 [media.Parser](extractor/media/README.md) 为准。原方案用 [mp4ff v0.63.0](https://github.com/Eyevinn/mp4ff/blob/v0.63.0/mp4/trak.go) 按需读取普通 MP4、MOV、M4A 的样本，视频限 H.264、H.265，音频限 AAC-LC。注册时仅声明已支持的扩展名，解析时再检查实际轨道和编码。对请求处理却不支持的轨道返回明确错误，不静默丢掉音频或画面。首版不加后端切换接口。

- 音频由 [unitedrhino/audio](https://github.com/unitedrhino/audio)（`0fd6810d415f`）解码并重采样。校正起点和尾部填充后按模型限制分段，调用宿主的 `RecognizeAudio`。本次验证到 16 kHz 单声道 PCM。当前回调采用 PCM16 WAV。
- 画面按目标时间选取可独立解码的同步样本，用轨道参数集和样本生成 Annex-B 数据，交给 [unitedrhino/video v0.5.0](https://github.com/unitedrhino/video) 的 `snapshot` 生成 JPEG，再由宿主的 `DescribeFrame` 调多模态模型。记录实际显示时间。采样点落在两帧之间时，首版可取邻近的可解码帧并去重。精确取非关键帧需要从前面的随机访问点连续解码。定时抽帧不提供场景检测。
- 两路结果沿用第 4 节的时间块，交给现有分块器。Source、Worker 和分块器无需感知容器或模型。所测联犀视频库要求 Go 1.27.4，音频库要求 Go 1.27.0，建议将媒体包放在独立 Go 模块，保留根模块的 Go 1.21 要求。

### 样本与结果

临时 Go 1.27.5 模块，`CGO_ENABLED=0`，运行时 `PATH=/nonexistent`。FFmpeg 仅用于生成样本和对照。11 个文件各约 4 秒，视频为 256×144、12 fps 测试图，音频为 480 Hz 正弦波。验证了解封装、解码输出和部分时间定位，未调用模型。

| 路径 | 样本与实测结果 |
| --- | --- |
| mp4ff + 联犀两库 | 普通 H.264 MP4、H.264 MOV、H.265 MP4、无声 H.264 MP4 各得到 48 张可解码 JPEG。另一次只读取 2 秒处的同步视频样本，各得到一张 JPEG。前三个文件和 M4A 的 AAC 均能转为 PCM。 |
| [avkit/container v0.25.1](https://github.com/go-avkit/avkit/blob/v0.25.1/container/read.go) + 联犀两库 | H.264 + AAC 的 MKV 和分片 MP4 均输出 JPEG 和 PCM。WAV 可重采样，WebM 可解出 Opus 音轨。此路线读取上述 MOV 时缺少 AAC 配置。 |
| avkit/container + [go-avkit/decode v0.20.7](https://github.com/go-avkit/decode/blob/v0.20.7/poster.go) | VP9 + Opus 的 WebM 取得 2 秒处的解码画面和音频，MP3、FLAC 可解为 PCM。MOV 的 AAC 配置问题仍在。 |
| [mediacommon/pmp4 v2.11.0](https://pkg.go.dev/github.com/bluenviron/mediacommon/v2/pkg/formats/pmp4) | 能读取普通 MP4 和 M4A 的轨道表。该 MOV 未读到完整编码信息，分片 MP4 被拒绝。 |

MOV 样本将 AAC 配置放在 [wave/esds](https://github.com/Eyevinn/mp4ff/blob/v0.63.0/mp4/wave.go)。直接用 mp4ff 读取该配置后，同一音频解码器正常工作。无需猜测声道或采样率，也不能据此推断任意 MOV 均可处理。

### 扩大支持范围前的验证

1. 时间轴。原始 AAC 包全部解码后得到 64,512 个 16 kHz 样本，比 4 秒的 64,000 个多 32 ms。需根据编辑列表、编码延迟和尾部填充裁剪，不能固定扣减 32 ms。还需验证变帧率、音轨延迟、非同步采样点及跨段时间回填。
2. 资源上限。mp4ff 可延迟读取媒体数据并按样本取文件区间。avkit 的 `Samples` 返回整轨样本，所测 `PosterFrame` 也调用了它。未验证长文件内存峰值、取消和异常输入，暂不能据此承诺 4 GiB 或 4 小时。若需扩展到 MKV、WebM、MP3、FLAC，再评估按需读取与解码，避免首版同时维护两条路径。
