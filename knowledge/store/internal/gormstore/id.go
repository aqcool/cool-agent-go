package gormstore

import (
	"context"

	"github.com/sony/sonyflake"
)

// 单进程共用一个序列，固定节点号避免依赖宿主的私网地址。
var sharedIDs, sharedIDsErr = sonyflake.New(sonyflake.Settings{
	MachineID: func() (uint16, error) { return 0, nil },
})

func defaultID(context.Context) (int64, error) {
	id, err := sharedIDs.NextID()
	return int64(id), err
}

func (s *Store) nextID(ctx context.Context) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	id, err := s.idGenerator(ctx)
	if err != nil {
		return 0, err
	}
	if id <= 0 {
		return 0, invalid("generated id must be positive")
	}
	return id, nil
}
