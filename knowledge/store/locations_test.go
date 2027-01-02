package store_test

import (
	"encoding/json"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/location"
)

func TestLocationsJSON(t *testing.T) {
	start, end := int64(0), int64(50)
	box := [4]float32{0, 0, 1, 1}
	for _, tc := range []struct {
		locations []location.Span
		want      string
	}{
		{[]location.Span{}, `[]`},
		{[]location.Span{{BlockID: "a", Page: 3}}, `[{"block_id":"a","page":3}]`},
		{[]location.Span{{StartMS: &start, EndMS: &end}}, `[{"start_ms":0,"end_ms":50}]`},
		{[]location.Span{{Page: 1, Box: &box, Range: "A1:B2"}}, `[{"page":1,"box":[0,0,1,1],"range":"A1:B2"}]`},
		{[]location.Span{{StartByte: &start, EndByte: &end}}, `[{"start_byte":0,"end_byte":50}]`},
	} {
		got, err := json.Marshal(tc.locations)
		if err != nil || string(got) != tc.want {
			t.Fatalf("locations encoded as %s, want %s, err %v", got, tc.want, err)
		}
	}
}
