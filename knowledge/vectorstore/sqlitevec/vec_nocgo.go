//go:build !cgo

package sqlitevec

import vecembed "github.com/asg017/sqlite-vec-go-bindings/ncruces"

// NOTE:
// This file only preserves a minimal helper path for builds without cgo.
// It does not provide a full nocgo runtime for knowledge/sqlitevec.
// A non-cgo SQLite driver and sqlite-vec registration path would still be
// required before this backend can run without cgo.
// 此文件仅为禁用 CGO 的构建保留最少量辅助功能，并非完整运行时；若要在无 CGO 下运行，仍需相应 SQLite 驱动和扩展注册方式。

func vecAuto() {}

func vecSerializeFloat32(vector []float32) ([]byte, error) {
	return vecembed.SerializeFloat32(vector)
}
