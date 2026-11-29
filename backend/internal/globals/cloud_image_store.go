package globals

import "context"

// CloudImage 已从 provisioner（如魔方云）同步入库的一条镜像/操作系统。
// 按(provisioner, node)归类：同一节点的所有商品共用其镜像列表；
// 客户下单时从这里选系统，选中的 OsId 作为开通参数 os 传给 provisioner。
type CloudImage struct {
	Id        int64  `json:"id"`
	OsId      string `json:"os_id"`   // provisioner 侧镜像ID（创建主机的 os 参数）
	OsName    string `json:"os_name"` // 展示名，如 CentOS-7.6.1810-x64
	GroupName string `json:"group_name,omitempty"`
	Sort      int    `json:"sort"`
}

const cloudImageTableDDL = `
CREATE TABLE IF NOT EXISTS cloud_images (
	id          bigserial    PRIMARY KEY,
	provisioner varchar(64)  NOT NULL,
	region      varchar(64)  NOT NULL DEFAULT '',
	node        varchar(64)  NOT NULL DEFAULT '',
	os_id       varchar(64)  NOT NULL,
	os_name     varchar(255) NOT NULL DEFAULT '',
	group_name  varchar(128) NOT NULL DEFAULT '',
	sort        int          NOT NULL DEFAULT 0,
	synced_at   timestamptz  NOT NULL DEFAULT now(),
	UNIQUE (provisioner, node, os_id)
)`

// initCloudImageStore 建表。由 InitPluginManager 一并调用。
func initCloudImageStore(ctx context.Context) error {
	if DB == nil || DB.Pool == nil {
		return nil
	}
	_, err := DB.Pool.Exec(ctx, cloudImageTableDDL)
	return err
}

// ReplaceCloudImages 用最新一批镜像整体替换某(provisioner,node)的记录（先删后插，
// 保证已下架镜像被清理）。imgs 为空时等价于清空该节点镜像。
func ReplaceCloudImages(ctx context.Context, provisioner, region, node string, imgs []CloudImage) (int, error) {
	if DB == nil || DB.Pool == nil {
		return 0, nil
	}
	tx, err := DB.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx,
		`DELETE FROM cloud_images WHERE provisioner = $1 AND node = $2`, provisioner, node); err != nil {
		return 0, err
	}
	n := 0
	for i, im := range imgs {
		if im.OsId == "" {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO cloud_images (provisioner, region, node, os_id, os_name, group_name, sort, synced_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7, now())
			 ON CONFLICT (provisioner, node, os_id)
			 DO UPDATE SET os_name = EXCLUDED.os_name, group_name = EXCLUDED.group_name,
			               region = EXCLUDED.region, sort = EXCLUDED.sort, synced_at = now()`,
			provisioner, region, node, im.OsId, im.OsName, im.GroupName, i); err != nil {
			return 0, err
		}
		n++
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return n, nil
}

// ListCloudImages 取某(provisioner,node)已同步的镜像，供客户下单选择。
func ListCloudImages(ctx context.Context, provisioner, node string) ([]CloudImage, error) {
	if DB == nil || DB.Pool == nil {
		return nil, nil
	}
	rows, err := DB.Pool.Query(ctx,
		`SELECT id, os_id, os_name, group_name, sort FROM cloud_images
		 WHERE provisioner = $1 AND node = $2 ORDER BY sort, id`, provisioner, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CloudImage{}
	for rows.Next() {
		var im CloudImage
		if err := rows.Scan(&im.Id, &im.OsId, &im.OsName, &im.GroupName, &im.Sort); err != nil {
			return nil, err
		}
		out = append(out, im)
	}
	return out, rows.Err()
}
