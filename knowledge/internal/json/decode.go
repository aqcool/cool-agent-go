// Package json provides number-preserving JSON decoding for knowledge documents.
// 为知识文档提供保留数值精度的 JSON 解码。
package json

import (
	"bytes"
	"encoding/json"
)

// Unmarshal decodes a single JSON value, preserving numbers in interface values
// as json.Number. Like json.Unmarshal, it rejects trailing non-whitespace content
// before decoding into dest.
// 解码单个 JSON 值，接口中的数字保留为 json.Number；与 json.Unmarshal 一样，写入目标前会拒绝尾随的非空白内容。
func Unmarshal(raw []byte, dest any) error {
	var value json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()
	return decoder.Decode(dest)
}
