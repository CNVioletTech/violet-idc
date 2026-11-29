package admin_login_record_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_login_record"
)

const timeLayout = "2006-01-02 15:04:05"

// toLoginRecordInfo 把实体映射成接口返回结构。
//
// 不能只靠 utils.Copy：ip 是 netip.Addr、时间是 types.JsonTime，
// 目标结构里都是 string，泛型拷贝对不上类型会整列丢空；
// admin_id 与 userId 字段名也不同，同样拷不过去。
func toLoginRecordInfo(r *entity.LoginRecord) *admin_login_record.LoginRecordInfo {
	if r == nil {
		return nil
	}

	info := &admin_login_record.LoginRecordInfo{
		Id: r.Id,
		// admin_id 可空（客户登录、用户名不存在的失败），空值落到 0，
		// 前端据此显示"—"而不是 #0
		UserId:      int64(r.AdminId),
		Username:    r.Username,
		Os:          string(r.Os),
		Device:      string(r.Device),
		Browser:     string(r.Browser),
		LoginType:   int32(r.LoginType),
		Comments:    string(r.Comments),
		TenantId:    r.TenantId,
		Result:      int32(r.Result),
		FailReason:  string(r.FailReason),
		SubjectType: r.SubjectType,
	}
	if r.Ip.IsValid() {
		info.Ip = r.Ip.String()
	}
	if t := r.CreatedAt.ToTime(); !t.IsZero() {
		info.CreateTime = t.Format(timeLayout)
	}
	if t := r.UpdatedAt.ToTime(); !t.IsZero() {
		info.UpdateTime = t.Format(timeLayout)
	}
	return info
}
