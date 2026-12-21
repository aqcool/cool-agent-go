//go:build cgo

package sqlitevec

import vec "github.com/asg017/sqlite-vec-go-bindings/cgo"

func vecAuto() {
	vec.Auto()
}

func vecSerializeFloat32(vector []float32) ([]byte, error) {
	return vec.SerializeFloat32(vector)
}
