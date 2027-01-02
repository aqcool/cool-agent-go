package codeast

import "testing"

func TestParseConcurrency(t *testing.T) {
	tests := []struct {
		name string        `desc:"测试用例名称"`
		opts []ParseOption `desc:"配置选项"`
		want int           `desc:"预期结果"`
	}{
		{
			name: "no options returns zero",
			opts: nil,
			want: 0,
		},
		{
			name: "single option returns value",
			opts: []ParseOption{WithParseConcurrency(4)},
			want: 4,
		},
		{
			name: "last option wins",
			opts: []ParseOption{WithParseConcurrency(2), WithParseConcurrency(8)},
			want: 8,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseConcurrency(tc.opts)
			if got != tc.want {
				t.Fatalf("ParseConcurrency() = %d, want %d", got, tc.want)
			}
		})
	}
}
