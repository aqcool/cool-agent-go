package extractor_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

func TestDocumentLayoutJSON(t *testing.T) {
	// 空白页保留页码，跨页正文与图注分别通过位置和块 ID 定位。
	const layout = `{
		"pages": [{"width": 800, "height": 1200}, {}, {"rotation": 90}],
		"blocks": [
			{"id":"1","type":"heading","text":"移交清册","level":1},
			{"id":"2","type":"text","text":"移交说明","locations":[
				{"page":1,"box":[0,0.75,1,1]}, {"page":3}
			]},
			{"id":"3","type":"image","uri":"assets/3.png","confidence":0},
			{"id":"4","type":"caption","text":"图一","target_id":"3"}
		]
	}`
	var doc extractor.Document
	require.NoError(t, json.Unmarshal([]byte(layout), &doc))
	require.Equal(t, extractor.BlockHeading, doc.Blocks[0].Type)
	require.Nil(t, doc.Blocks[0].Confidence)
	zero := float32(0)
	require.Equal(t, &zero, doc.Blocks[2].Confidence)
	require.Equal(t, doc.Blocks[2].ID, doc.Blocks[3].TargetID)
	data, err := json.Marshal(doc)
	require.NoError(t, err)
	require.JSONEq(t, layout, string(data))
}

func TestDocumentTableJSON(t *testing.T) {
	const layout = `{
		"pages": [{"name":"移交清单"},{"name":"续表"}],
		"blocks": [
			{"id":"1","type":"table","locations":[{"page":1,"range":"A1:B3"}],
			 "table":{"rows":[["档案信息",""],["0075","1998"],["0075","1998"]],
			          "header_rows":1,"merges":[[0,0,1,2]]}},
			{"id":"2","type":"table","locations":[{"page":2}],"continued_from":"1",
			 "table":{"html":"<table><tr><td>续表</td></tr></table>"}}
		]
	}`
	var doc extractor.Document
	require.NoError(t, json.Unmarshal([]byte(layout), &doc))
	require.Equal(t, extractor.BlockTable, doc.Blocks[0].Type)
	require.Equal(t, [][4]int{{0, 0, 1, 2}}, doc.Blocks[0].Table.Merges)
	require.Equal(t, doc.Blocks[0].ID, doc.Blocks[1].ContinuedFrom)
	data, err := json.Marshal(doc)
	require.NoError(t, err)
	require.JSONEq(t, layout, string(data))
}

func TestDocumentMediaJSON(t *testing.T) {
	const layout = `{
		"media":{"duration_ms":6000,"width":1280,"height":720,"rotation":90,
		         "audio_codec":"aac","video_codec":"h264","sample_rate":48000,"channels":2},
		"blocks":[{"id":"s1","type":"video_scene","text":"Meeting",
		           "locations":[{"start_ms":0,"end_ms":6000}]}]
	}`
	var doc extractor.Document
	require.NoError(t, json.Unmarshal([]byte(layout), &doc))
	require.NotNil(t, doc.Media)
	require.Equal(t, int64(6000), doc.Media.DurationMS)
	require.Equal(t, 1280, doc.Media.Width)
	require.Equal(t, 90, doc.Media.Rotation)
	data, err := json.Marshal(doc)
	require.NoError(t, err)
	require.JSONEq(t, layout, string(data))
}
