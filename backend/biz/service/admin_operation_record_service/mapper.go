package admin_operation_record_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_operation_record"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/middleware"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

const operationRecordTimeLayout = "2006-01-02 15:04:05"

// maskStoredRecord 给出去之前再打一遍码：老版本写进库的行里可能有明文密钥。
func maskStoredRecord(row *entity.OperationRecord) {
	uri, params := middleware.MaskStoredOperation(string(row.Method), string(row.Url), string(row.Params))
	row.Url, row.Params = zeronull.Text(uri), zeronull.Text(params)
}

// fillOperationRecordTimes 回填操作记录的创建/更新时间。
//
// entity 的 CreatedAt/UpdatedAt 与 proto 的 CreateTime/UpdateTime 名字不同，
// 泛型拷贝静默丢弃：实测库里 created_at 有值而接口返回 createTime=""，
// 操作记录列表按时间排序却显示不出时间。
//
// nickname/username 不在本表上，由 enrichOperationRecordOperators 单独补。
func fillOperationRecordTimes(info *admin_operation_record.OperationRecordInfo, row *entity.OperationRecord) {
	if info == nil || row == nil {
		return
	}
	info.CreateTime = row.CreatedAt.ToTime().Format(operationRecordTimeLayout)
	if t := row.UpdatedAt.ToTime(); !t.IsZero() {
		info.UpdateTime = t.Format(operationRecordTimeLayout)
	}
}

func fillOperationRecordTimesList(infos []*admin_operation_record.OperationRecordInfo, rows []entity.OperationRecord) {
	if len(infos) != len(rows) {
		return
	}
	for i, info := range infos {
		fillOperationRecordTimes(info, &rows[i])
	}
}

// enrichOperationRecordOperators 补齐操作人的用户名与昵称。
//
// operation_records 只存 user_id，操作记录列表的「操作人」两列恒为空，
// 审计时看到的是一串数字 ID，判断不了是谁做的。
// 该列外键指向 admins（fk_operation_records_user_id REFERENCES admins(id)），
// 所以查的是管理员表而不是 users。
//
// 一页只多一次查询：按 user_id 去重后一次 = ANY(...) 查回来（见 repo.FindAdminIdentities）。
func enrichOperationRecordOperators(ctx context.Context, infos []*admin_operation_record.OperationRecordInfo) {
	if len(infos) == 0 {
		return
	}
	ids := make([]int64, 0, len(infos))
	for _, info := range infos {
		if info != nil {
			ids = append(ids, info.UserId)
		}
	}
	identities := repo.FindAdminIdentities(ctx, ids)
	for _, info := range infos {
		if info == nil {
			continue
		}
		if id, ok := identities[info.UserId]; ok {
			info.Username = id.Username
			info.Nickname = id.Nickname
		}
	}
}
