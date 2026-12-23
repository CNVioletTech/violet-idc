package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminRenewServiceInstance 管理端手动续费
// TODO: integrate with pricing_service/order_service
func (s *ServiceInstanceService) AdminRenewServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminRenewServiceInstanceReq) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for renew, id=%v", req.Id)
		return &resp, code.ServiceInstanceNotFound
	}
	if existing.Status == 4 {
		return &resp, code.ServiceInstanceTerminated
	}
	expected, hasExpected, valid := expectedExpireAt(c)
	if !valid {
		return &resp, code.InvalidRequest
	}
	// 同一台机器的手工续费还在进行中（本地已续、正在当场同步上游）时拒绝再次提交（renew-02）
	release, busy := acquireAdminRenewGuard(ctx, req.Id)
	if busy {
		return &resp, code.AdminRenewInProgress
	}
	defer release()
	// 带了弹窗里看到的到期日：和库里当前的按秒比较，不一致就拒绝（renew-02）。上一次其实已经续上了
	// （504 以后才做完）、管理员没刷新又点一次，这里拦住。拿到防重键以后再读，读到的是上一次做完以后的值。
	// 比对通过的这个到期日原样交给 repo 做条件更新（E9）：比对完、写库之前别的续费 / 到期处理改了到期日的，同样拒绝。
	var expect *time.Time
	if hasExpected {
		cur := s.service_instanceRepo.FindByID(ctx, req.Id)
		if cur == nil {
			return &resp, code.ServiceInstanceNotFound
		}
		if !sameExpiry(expected, time.Time(cur.ExpiresAt)) {
			hlog.CtxWarnf(ctx, "admin renew si=%d: 弹窗里的到期日 %q 和库里的 %s 不一致，拒绝", req.Id, expected, formatTime(time.Time(cur.ExpiresAt)))
			return &resp, code.AdminRenewExpiryChanged
		}
		existing = cur
		at := time.Time(cur.ExpiresAt)
		expect = &at
	}

	periods := int32(1)
	if req.Periods != nil && *req.Periods > 0 {
		periods = *req.Periods
	}

	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}

	cycle := adminRenewCycle(req.BillingCycle, string(existing.BillingCycle))
	out, err := s.service_instanceRepo.AdminRenewServiceInstance(ctx, req.Id, cycle, periods, reason, expect)
	switch {
	case errors.Is(err, repo.ErrRenewExpiryChanged):
		hlog.CtxWarnf(ctx, "admin renew si=%d: 比对完弹窗里的到期日以后、写库之前，到期日已被别的续费 / 到期处理改过，拒绝", req.Id)
		return &resp, code.AdminRenewExpiryChanged
	case errors.Is(err, repo.ErrRenewTerminated):
		return &resp, code.ServiceInstanceTerminated
	case errors.Is(err, repo.ErrRenewNotFound):
		return &resp, code.ServiceInstanceNotFound
	case err != nil:
		hlog.CtxErrorf(ctx, "admin renew ServiceInstance failed, id=%v: %v", req.Id, err)
		return &resp, code.RenewFailed
	}

	// 到期实例已被 billing_cycle_check 停机，续费把 status 改回 1 之后
	// 还要通知远端解封，否则控制台显示运行中、机器仍停着。按这次续费实际写进去的结果判断（E3）。
	// 管理员暂停期间到期的，续费后回到「已暂停」、不解封（E6，见 repo renewExtend），回包带 admin_suspend_kept 给前端提示。
	if out.Resumed() {
		SyncRemoteByID(ctx, req.Id, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerAdmin, Actor: adminTaskActor(c)})
	}
	if out.KeptAdminSuspend() {
		hlog.CtxInfof(ctx, "admin renew si=%d: 管理员暂停的实例续费后仍是「已暂停」（续费前 status=%d），不去上游解除暂停", req.Id, out.PrevStatus)
		noteAdminSuspendKept(ctx)
	}
	// 转售上游那一份也按同样的周期和期数续上：不管是线下收了钱还是送时长，上游不续，到期照样停机。
	// 会花上游余额；不需要续费同步的渠道直接算做完。失败落任务重试，响应带 notice。
	// 客户约了降配又提前续过费、上游还欠着那几期的，一起等降配生效以后再续满（held_renew.go）。
	SyncRemoteByID(ctx, req.Id, SyncRequest{Verb: VerbRenew, Trigger: TriggerAdmin, BillingCycle: cycle,
		Periods: int(periods), PrevExpires: out.PrevExpires, Actor: adminTaskActor(c)})

	return &resp, code.Success
}

// RenewKeepsAdminSuspend 后台续费以后会不会仍停在「已暂停」（E6，给续费弹窗提示用）：实例是已过期或已暂停、
// 暂停标记是管理员暂停（extra.suspension.code=admin）。和 repo.renewExtend 同一条规则：管理员暂停期间到期的，
// 续费只延长到期日、回到「已暂停」，不去上游解除暂停；本来就是已暂停的，续费不动状态。
// 只看管理端出口给的 status 和 extra（管理端不去 extra 里的键），不另读库。
func RenewKeepsAdminSuspend(info *service_instance.ServiceInstanceInfo) bool {
	if info == nil {
		return false
	}
	if info.Status != int32(repo.ServiceInstanceStatusExpired) && info.Status != int32(repo.ServiceInstanceStatusSuspended) {
		return false
	}
	s := info.GetExtra().GetFields()[suspendreason.ExtraKey].GetStructValue()
	return s.GetFields()["code"].GetStringValue() == suspendreason.CodeAdmin
}

// adminRenewGuardTTL 手工续费防重键的有效期：一次请求最多当场同步两次上游（解除暂停 + 续费同步，各 inlineSyncTimeout），
// 再留几分钟余量。正常做完就删掉；进程中途死掉的，过了这个时间自动失效。
var adminRenewGuardTTL = 2*inlineSyncTimeout + 5*time.Minute

// acquireAdminRenewGuard 手工续费的防重键（renew-02）：同一台机器同一时刻只放一个手工续费请求进来。
//
// 手工续费先在本地延长到期，再当场同步上游，上游慢时最长要 10 分钟，超过 nginx 的 180 秒浏览器就 504 了，
// 后端照样做完。管理员看到 504、弹窗还开着就再点一次：本地再续一遍，上游也跟着多续一遍（手工续费不收客户的钱，
// 多出来的是白送，上游那份是站长付的）。
// 防重键放在缓存里（SetNX），多副本共用 Redis 时也挡得住；缓存用不了时放行（只记日志），不让缓存故障挡住后台操作。
// busy=true 表示上一次还没做完；否则调用方做完以后调 release 删键。
func acquireAdminRenewGuard(ctx context.Context, siID int64) (release func(), busy bool) {
	c := globals.CacheClient
	if c == nil {
		return func() {}, false
	}
	key := "admin_renew_inflight:" + strconv.FormatInt(siID, 10)
	ok, err := c.SetNX(ctx, key, time.Now().Format(time.RFC3339), adminRenewGuardTTL)
	if err != nil {
		hlog.CtxWarnf(ctx, "admin renew si=%d: 防重键写入失败（照常续费）: %v", siID, err)
		return func() {}, false
	}
	if !ok {
		hlog.CtxWarnf(ctx, "admin renew si=%d: 上一次手工续费还没做完，拒绝重复提交", siID)
		return nil, true
	}
	return func() {
		if err := c.Del(context.WithoutCancel(ctx), key); err != nil {
			hlog.CtxWarnf(ctx, "admin renew si=%d: 删除防重键失败（%v 后自动失效）: %v", siID, adminRenewGuardTTL, err)
		}
	}, false
}

// expectedExpireAt 请求体里可选的 expected_expire_at：前端打开续费弹窗时管理端实例接口给的到期时间，原样传回来。
// 这个字段不在生成的请求结构里（改 IDL 要重新生成代码），直接从请求体读：JSON 里没有这个键或是 null 算没带，
// 带了就必须是字符串；表单提交的也认。valid=false 表示带了但不是字符串、或者写法认不出（见 sameExpiry）。
func expectedExpireAt(c *app.RequestContext) (expected string, has, valid bool) {
	if c == nil {
		return "", false, true
	}
	if body := c.Request.Body(); len(body) > 0 && strings.HasPrefix(strings.TrimSpace(string(body)), "{") {
		var m map[string]any
		if err := sonic.Unmarshal(body, &m); err == nil {
			v, ok := m["expected_expire_at"]
			if !ok || v == nil {
				return "", false, true
			}
			s, isStr := v.(string)
			return s, true, isStr && expiryLayoutOK(s)
		}
	}
	if v := c.FormValue("expected_expire_at"); v != nil {
		return string(v), true, expiryLayoutOK(string(v))
	}
	return "", false, true
}

// expiryLayoutOK expected_expire_at 的写法认不认得出：空串、「2006-01-02 15:04:05」、RFC 3339。
func expiryLayoutOK(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	if _, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return true
	}
	_, err := time.Parse("2006-01-02 15:04:05", s)
	return err == nil
}

// sameExpiry 弹窗里的到期日和库里当前的是不是同一秒。认两种写法：
//   - 「2006-01-02 15:04:05」：管理端实例接口给出去的就是这个（formatTime），按同一个格式、同一个时区比；
//   - RFC 3339（带时区，可以带小数秒）：按 Unix 秒比。
//
// 空串表示弹窗打开时没有到期日。认不出的写法一律算不一致（宁可让管理员刷新再点，也不多续）。
func sameExpiry(expected string, cur time.Time) bool {
	s := strings.TrimSpace(expected)
	if s == "" {
		return cur.IsZero()
	}
	if cur.IsZero() {
		return false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Unix() == cur.Unix()
	}
	if _, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return formatTime(cur) == s
	}
	return false
}

// adminRenewCycle 决定管理端手工续费实际延长哪一种周期。
//
// 管理端协议里 billing_cycle 是整型（1月 2季 3半年 4年），表达不了
// hourly / biennially / triennially 三档。原来整型直接喂给 repo，这三档
// 全部落到 default 按「月」延期：给两年期实例续 1 期只延了 1 个月。
// 所以对整型表达不出来的周期，一律回退到实例自身的 billing_cycle；
// 其余四档仍尊重管理员显式选择（"再给他加 3 个月"这类运营操作）。
// daily（迁移来的按天付，#116 R11）同样表达不出来：后台实例列表的续费弹窗对它默认传 1（按月），
// 不回退的话续 1 期给一个月。
func adminRenewCycle(reqCycle int32, instanceCycle string) string {
	switch instanceCycle {
	case "hourly", "biennially", "triennially", "daily":
		return instanceCycle
	}
	switch reqCycle {
	case 2:
		return "quarterly"
	case 3:
		return "semi_annually"
	case 4:
		return "annually"
	case 1:
		return "monthly"
	}
	// 未指定：跟随实例自身周期，空值时按月（与 repo.addCycle 的 default 一致）
	if instanceCycle != "" {
		return instanceCycle
	}
	return "monthly"
}
