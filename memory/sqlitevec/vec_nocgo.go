//go:build !cgo

package sqlitevec

import vecembed "github.com/asg017/sqlite-vec-go-bindings/ncruces"

func vecAuto() {}

func vecSerializeFloat32(vector []float32) ([]byte, error) {
	return vecembed.SerializeFloat32(vector)
}
