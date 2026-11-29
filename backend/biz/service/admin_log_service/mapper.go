package admin_log_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_log"

	"github.com/bytedance/sonic"
)

const logTimeLayout = "2006-01-02 15:04:05"

// toLogInfo 手写 entity.Log → admin_log.LogInfo 的映射。
//
// 这一对**不能**走 utils.Copy：三对字段同名但类型接不上，而默认 copier 没开 Skip，
// 同名类型不兼容会直接 panic（被 Hertz recovery 兜成 500），不是静默丢值：
//
//	UserId / AdminId  zeronull.Int8 → *int32
//	Ip                netip.Addr    → string
//
// 实测 utils.Copy[admin_log.LogInfo](&entity.Log{...}) 抛
// 「field «UserId» of type «zeronull.Int8» is not assignable to field «UserId» of type «*int32»」。
// 这几个接口目前没有 handler 也没注册路由，是打不到的死代码，所以线上没炸过 ——
// 但只要有人给它接上路由，第一次调用就是 500。改成显式映射把这颗雷拆掉，
// 不额外注册路由。
func toLogInfo(row *entity.Log) *admin_log.LogInfo {
	if row == nil {
		return nil
	}
	info := &admin_log.LogInfo{
		Id:        row.Id,
		RequestId: row.RequestId,
		Method:    row.Method,
		Route:     row.Route,
		UserId:    int32PtrOrNil(int64(row.UserId)),
		AdminId:   int32PtrOrNil(int64(row.AdminId)),
		Headers:   jsonStrPtr(row.Headers),
		Request:   jsonStrPtr(row.Request),
		Response:  jsonStrPtr(row.Response),
	}
	// 零值 netip.Addr 的 String() 是 "invalid IP"，直接给前端会当成一个 IP 显示
	if row.Ip.IsValid() {
		info.Ip = row.Ip.String()
	}
	if t := row.CreatedAt.ToTime(); !t.IsZero() {
		info.CreatedAt = t.Format(logTimeLayout)
	}
	return info
}

func toLogInfos(rows []entity.Log) []*admin_log.LogInfo {
	out := make([]*admin_log.LogInfo, 0, len(rows))
	for i := range rows {
		out = append(out, toLogInfo(&rows[i]))
	}
	return out
}

// int32PtrOrNil 0 表示「没有关联账号」（列可空），返回 nil 让 JSON 里是 null 而不是 0
func int32PtrOrNil(v int64) *int32 {
	if v == 0 {
		return nil
	}
	n := int32(v)
	return &n
}

// jsonStrPtr jsonb 列在 proto 里是可空字符串，序列化失败或为空时返回 nil，
// 不能让一条日志的请求体解析不出来就把整个接口打挂
func jsonStrPtr(v any) *string {
	if v == nil {
		return nil
	}
	if s, ok := v.(string); ok {
		return &s
	}
	raw, err := sonic.MarshalString(v)
	if err != nil {
		return nil
	}
	return &raw
}
