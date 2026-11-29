package login_audit_service

import (
	"context"
	"time"

	"Printf/backend_template/internal/globals"
)

// OwnRecordLimit 个人中心「最近登录记录」一次给多少条。
const OwnRecordLimit = 20

// OwnRecord 本人可见的一条登录记录（个人中心用）。
//
// 刻意不带两列：
//   - fail_reason：区分了「账号不存在 / 密码错误 / 已锁定」，这些只进审计、
//     绝不出现在任何响应里（见 biz/middleware/init.go 的 userLoginFailure）。
//   - comments：模拟登录那行写着操作管理员的名字和 ID，客户只该看到
//     「平台代登录」这个事实（login_type=3），不该拿到后台人员信息。
type OwnRecord struct {
	CreatedAt time.Time `json:"created_at"`
	IP        string    `json:"ip"`
	LoginType int16     `json:"login_type"`
	Result    int16     `json:"result"`
	OS        string    `json:"os"`
	Browser   string    `json:"browser"`
	Device    string    `json:"device"`
}

const ownSelect = `
	SELECT lr.created_at, host(lr.ip), lr.login_type, lr.result,
	       COALESCE(lr.os, ''), COALESCE(lr.browser, ''), COALESCE(lr.device, '')
	  FROM login_records lr`

// ListOwnUserRecords 客户本人最近的登录记录。
//
// 客户行没有可用的主体 ID（admin_id 有指向 admins 的外键，只能留空），
// 按用户名匹配：账号存在时成功和失败两类记录写的都是解析后的真实用户名
// （verifyUserCredentials / code_login / register / impersonate），
// 而用户名不复用（注销账号仍占着唯一索引），不会串到别人身上。
// 用户名不存在的扫号记录本来就不属于任何人，查不到是对的。
func ListOwnUserRecords(ctx context.Context, userID int64) ([]OwnRecord, error) {
	return queryOwn(ctx, ownSelect+`
	 WHERE lr.subject_type = 'user'
	   AND lr.username = (SELECT u.username FROM users u WHERE u.id = $1)
	 ORDER BY lr.created_at DESC, lr.id DESC
	 LIMIT $2`, userID, OwnRecordLimit)
}

// ListOwnAdminRecords 管理员本人最近的登录记录（按 admin_id，含失败）。
func ListOwnAdminRecords(ctx context.Context, adminID int64) ([]OwnRecord, error) {
	return queryOwn(ctx, ownSelect+`
	 WHERE lr.subject_type = 'admin' AND lr.admin_id = $1
	 ORDER BY lr.created_at DESC, lr.id DESC
	 LIMIT $2`, adminID, OwnRecordLimit)
}

func queryOwn(ctx context.Context, sql string, id int64, limit int) ([]OwnRecord, error) {
	rows, err := globals.DB.Pool.Query(ctx, sql, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OwnRecord, 0, limit)
	for rows.Next() {
		var r OwnRecord
		if err := rows.Scan(&r.CreatedAt, &r.IP, &r.LoginType, &r.Result, &r.OS, &r.Browser, &r.Device); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
