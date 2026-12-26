package store_test

import (
	"encoding/json"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func TestLocatorJSON(t *testing.T) {
	start, end := int64(0), int64(50)
	for _, tc := range []struct {
		locator store.Locator
		want    string
	}{
		{store.Locator{}, `{}`},
		{store.Locator{Pages: []store.PageSpan{{Page: 3}}}, `{"pages":[{"page":3}]}`},
		{store.Locator{StartMS: &start, EndMS: &end}, `{"start_ms":0,"end_ms":50}`},
		{store.Locator{StartByte: &start, EndByte: &end}, `{"start_byte":0,"end_byte":50}`},
	} {
		got, err := json.Marshal(tc.locator)
		if err != nil || string(got) != tc.want {
			t.Fatalf("定位信息编码为 %s，期望 %s，错误 %v", got, tc.want, err)
		}
	}
}
