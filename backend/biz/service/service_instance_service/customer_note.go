package service_instance_service

// 客户备注（2.6.1 #110 A2）：客户给自己的实例写一句话（「生产库，别乱重启」），
// 存在 service_instance_customer_notes（1:1），和管理员内部备注 admin_notes 分开。
// 客户端实例详情、列表带出来，后台实例详情只读显示；不同步上游。

import (
	"context"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// CustomerNoteMaxRunes 客户备注、快照说明、备份备注最多几个字（按字符数算，汉字 / 字母 / emoji 都算 1 个）。
const CustomerNoteMaxRunes = 100

// NormalizeCustomerNote 去掉首尾空白，超长返回 ok=false。空串 = 清空备注。
// 快照说明（CreateVMSnapshot）和备份备注（CreateVMBackupNote）也用它，超长一律回 68229。
func NormalizeCustomerNote(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		return "", false
	}
	return s, utf8.RuneCountInString(s) <= CustomerNoteMaxRunes
}

// SetCustomerNote 写客户备注（覆盖写；空串 = 清空）。调用方先做归属校验和 NormalizeCustomerNote。
func SetCustomerNote(ctx context.Context, siID int64, note string, userID int64) error {
	_, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO service_instance_customer_notes (service_instance_id, note, updated_by, created_at, updated_at)
		VALUES ($1, $2, $3, NOW(), NOW())
		ON CONFLICT (service_instance_id) DO UPDATE SET
		  note = EXCLUDED.note, updated_by = EXCLUDED.updated_by, updated_at = NOW()`, siID, note, userID)
	return err
}

// CustomerNotesOf 批量读客户备注（没写过的不在结果里）。
func CustomerNotesOf(ctx context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT service_instance_id, note FROM service_instance_customer_notes WHERE service_instance_id = ANY($1) AND note <> ''`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "customer notes: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var note string
		if rows.Scan(&id, &note) == nil {
			out[id] = note
		}
	}
	return out
}

// CustomerNoteOf 单个实例的客户备注（没写过是空串）。
func CustomerNoteOf(ctx context.Context, siID int64) string {
	return CustomerNotesOf(ctx, []int64{siID})[siID]
}
