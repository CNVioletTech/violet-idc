package snowflake

import (
	"fmt"
	"sync"

	"github.com/sony/sonyflake"
)

var (
	sf   *sonyflake.Sonyflake
	once sync.Once
)

func Init(machineID uint16) {
	once.Do(func() {
		sf = sonyflake.NewSonyflake(sonyflake.Settings{
			MachineID: func() (uint16, error) {
				return machineID, nil
			},
		})
	})
}

func NextID() (uint64, error) {
	if sf == nil {
		Init(1)
	}
	id, err := sf.NextID()
	if err != nil {
		return 0, fmt.Errorf("generate snowflake id: %w", err)
	}
	return id, nil
}

func MustNextID() uint64 {
	id, err := NextID()
	if err != nil {
		panic(err)
	}
	return id
}
