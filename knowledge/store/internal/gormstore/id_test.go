package gormstore

import (
	"context"
	"errors"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"gorm.io/gorm"
)

func TestDefaultIDs(t *testing.T) {
	db := &gorm.DB{}
	const count = 1024
	ids := make(chan int64, count)
	for i := 0; i < 4; i++ {
		s, err := New(db, nil)
		if err != nil {
			t.Fatal(err)
		}
		if s.db != db {
			t.Fatal("未使用传入的数据库连接")
		}
		go func() {
			for j := 0; j < count/4; j++ {
				id, err := s.nextID(context.Background())
				if err != nil {
					t.Error(err)
				}
				ids <- id
			}
		}()
	}
	seen := make(map[int64]bool)
	for i := 0; i < count; i++ {
		id := <-ids
		if id <= 0 || seen[id] {
			t.Fatalf("无效或重复的主键 %d", id)
		}
		seen[id] = true
	}
}

func TestIDGeneratorValidation(t *testing.T) {
	for _, value := range []int64{0, -1} {
		s := Store{idGenerator: func(context.Context) (int64, error) { return value, nil }}
		if _, err := s.nextID(context.Background()); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("主键 %d 未被拦截 %v", value, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := Store{idGenerator: func(context.Context) (int64, error) {
		t.Fatal("请求已取消，仍调用了生成器")
		return 0, nil
	}}
	if _, err := s.nextID(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
