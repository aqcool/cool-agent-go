package knowledge

import (
	"context"
	"sync"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/internal/loader"
	"github.com/aqcool/cool-agent-go/log"
)

const loadHeartbeatInterval = 30 * time.Second

type loadReporter struct {
	cfg         *loadConfig `desc:"导入配置"`
	sourceNames []string    `desc:"本次导入涉及的知识源名称"`
	startTime   time.Time   `desc:"本次导入的开始时间"`
	buckets     []int       `desc:"文档大小统计的分桶边界"`
	totalFunc   func() int  `desc:"获取累计已处理文档数的函数"`

	mu            sync.Mutex     `desc:"保护统计信息和进度记录的互斥锁"`
	closeOnce     sync.Once      `desc:"确保心跳关闭操作只执行一次"`
	stats         *loader.Stats  `desc:"可选的文档大小统计"`
	lastLogged    map[string]int `desc:"每个知识源上次记录的进度计数"`
	heartbeatStop chan struct{}  `desc:"通知心跳协程停止的通道"`
	heartbeatDone chan struct{}  `desc:"心跳协程退出时关闭的通道"`
}

func newLoadReporter(cfg *loadConfig, sourceNames []string, start time.Time, buckets []int, totalFn func() int) *loadReporter {
	lr := &loadReporter{
		cfg:         cfg,
		sourceNames: sourceNames,
		startTime:   start,
		buckets:     buckets,
		totalFunc:   totalFn,
		lastLogged:  make(map[string]int),
	}
	if cfg.showStats {
		lr.stats = loader.NewStats(buckets)
	}
	if cfg.showProgress {
		lr.heartbeatStop = make(chan struct{})
		lr.heartbeatDone = make(chan struct{})
		go lr.runHeartbeat()
	}
	return lr
}

func (lr *loadReporter) enabled() bool {
	return lr.cfg.progressCallback != nil
}

func (lr *loadReporter) RecordStat(size int) {
	if lr.stats == nil {
		return
	}
	lr.mu.Lock()
	lr.stats.Add(size, lr.buckets)
	lr.mu.Unlock()
}

// Progress reports one progress update for a source. prevProcessed is that
// source's processed count before the update, which is what lets the reporter
// honour progressStepSize when a single update advances the count by a whole
// embedding batch instead of by one document.
// Progress 报告一个知识源的进度。prevProcessed 是更新前已处理的文档数，使一次推进整批文档时也能正确判断是否跨过报告边界。
func (lr *loadReporter) Progress(ctx context.Context, prevProcessed int, ev LoadProgressEvent) {
	if !lr.shouldReport(prevProcessed, ev) {
		return
	}
	if lr.cfg.showProgress {
		lr.mu.Lock()
		prev := lr.lastLogged[ev.SourceName]
		if ev.SourceProcessed != prev {
			log.InfofContext(ctx, "Processed %d/%d doc(s) | source %s | elapsed %s | ETA %s",
				ev.SourceProcessed, ev.SourceTotal, ev.SourceName,
				ev.SourceElapsed.Truncate(time.Second), ev.SourceETA.Truncate(time.Second))
			lr.lastLogged[ev.SourceName] = ev.SourceProcessed
		}
		lr.mu.Unlock()
	}
	if !lr.enabled() {
		return
	}
	ev.SourceNames = lr.sourceNames
	ev.Total = lr.totalFunc()
	ev.TotalElapsed = time.Since(lr.startTime)
	lr.cfg.progressCallback(ctx, ev)
}

// shouldReport reports whether an update crossed a progressStepSize boundary
// or completed the source.
//
// An update that advances the count by one document crosses a boundary
// exactly when the new count is a multiple of the step size, so the
// per-document path keeps reporting the same updates as before. An update that
// advances the count by a whole batch is reported when it moves the count into
// a later step, so one batch yields at most one update however many boundaries
// it crossed, and that update carries the real document count.
// shouldReport 判断进度是否跨过 progressStepSize 的报告边界，或当前源是否已经处理完成。逐篇处理时，计数恰为步长的倍数才跨过边界；按批处理时，只要进入下一步就报告一次，无论跨过多少边界，都报告实际已处理的文档数。
func (lr *loadReporter) shouldReport(prevProcessed int, ev LoadProgressEvent) bool {
	if ev.SourceProcessed == ev.SourceTotal {
		return true
	}
	step := lr.cfg.progressStepSize
	if step <= 0 {
		return true
	}
	return prevProcessed/step != ev.SourceProcessed/step
}

func (lr *loadReporter) Error(ctx context.Context, ev LoadProgressEvent, err error) {
	if !lr.enabled() {
		return
	}
	ev.SourceNames = lr.sourceNames
	ev.Total = lr.totalFunc()
	ev.TotalElapsed = time.Since(lr.startTime)
	ev.Err = err
	lr.cfg.progressCallback(ctx, ev)
}

func (lr *loadReporter) Done(ctx context.Context) {
	if !lr.enabled() {
		return
	}
	lr.cfg.progressCallback(ctx, LoadProgressEvent{
		SourceNames:  lr.sourceNames,
		Total:        lr.totalFunc(),
		TotalElapsed: time.Since(lr.startTime),
		Done:         true,
	})
}

func (lr *loadReporter) Close() {
	lr.closeOnce.Do(func() {
		if lr.heartbeatStop != nil {
			close(lr.heartbeatStop)
			<-lr.heartbeatDone
		}
		if lr.stats != nil && lr.stats.TotalDocs > 0 {
			lr.stats.Log(lr.buckets)
		}
	})
}

func (lr *loadReporter) runHeartbeat() {
	ticker := time.NewTicker(loadHeartbeatInterval)
	defer func() {
		ticker.Stop()
		close(lr.heartbeatDone)
	}()
	for {
		select {
		case <-ticker.C:
			log.Infof("Loader is still running – waiting for sources")
		case <-lr.heartbeatStop:
			return
		}
	}
}
