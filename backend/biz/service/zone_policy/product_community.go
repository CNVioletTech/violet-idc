package zone_policy

import (
	"context"

	"Printf/backend_template/biz/model/entity"
)

// productRealNamePolicy 社区版没有商品「实名要求」：一律跟随（库里留着的设置不生效）。
func productRealNamePolicy(context.Context, int64) string { return entity.ZonePolicyInherit }
