package realname_service

// 渠道核验通过后，把结论同步到**用户级**的「个人实名」（real 表，单数）。
//
// 系统里历史上有两套互不相干的实名：
//
//	用户级  real 表（r_user_id / r_name / r_kyc 密文 / r_status / r_times）
//	        用户 POST /v1/user/real/apply 提交 → 管理端 UpdateRealStatus 人工置 r_status
//	租户级  tenants.real_name_status + real_name_verifications
//	        渠道插件核验 或 管理端 Approve/Reject
//
// 2026-07 已合并为一套：**只保留租户级**，用户级的两个界面入口（用户端卡片、
// 管理端审核菜单）都已摘除，real 表转为只读历史档案。见下面"入口没了还留吗"。
//
// 结果就是：同一个人拿同一张身份证走支付宝认证通过后，租户级已是「已实名」，
// 个人实名还停在「审核中」（r_status=false，前端就是这么显示的）等一个可能永远
// 没人点的人工审批。渠道核验是对「这个姓名+这个证件号是不是本人」的权威结论，
// 结论出来了就该落到两边。
//
// ============ 为什么「记录不存在时不建记录」 ============
//
// real.r_kyc 是 **NOT NULL 的身份证号密文**（globals.RealKycCipher 加密的全量证件号），
// 而渠道路径为了不落敏感数据，库里只留掩码（见 maskCertNo：「完整证件号仅在发起核验时
// 透传给渠道，不落盘」）。也就是说到了回写这一步，我们手上**只有掩码，没有全量证件号**，
// 根本加密不出一个真的 r_kyc。凭空建记录只有两条路，两条都有害：
//
//  1. 塞空 bytea 或掩码当占位 → r_kyc 成了假密文。这一列上还有 idx_real_r_kyc 索引，
//     管理端 GetUserKyc 解密出来会是垃圾，等于往合规数据里注入假身份材料。
//  2. 更糟的是它**会把用户锁死**：user_real_service.SubmitRealApply 一上来就判
//     `existing != nil && existing.RStatus` → 直接返回「已完成实名认证，无需重复提交」。
//     一条 r_status=true 但没有真实证件密文的记录，会让用户此后永远补交不了真材料。
//
// 所以：**只更新已存在且确实提交过材料的记录**（这正好覆盖真实场景——用户先提交了
// 个人实名卡在审核中，再去走的渠道认证）。没有记录时只记一条 Warn 日志：用户之后
// 自己提交，走原本的人工审批路，什么都没被破坏。
//
// 同理，占位记录（create_default_real.go 建的那种 r_name='' / r_kyc 空）也不同步：
// 它同样没有证件材料，置 true 会触发上面第 2 条的锁死。
//
// ============ 入口没了，这个同步还留着吗？留 ============
//
// 2026-07 两套实名合并：用户端「个人实名」卡片和管理端「用户实名审核」菜单都摘掉了，
// real 表变成一张**只读历史档案**（数据按老板要求原封保留，供日后查历史提交记录）。
// 那么"渠道通过后回写 r_status"还有意义吗——结论是**保留**，四条理由：
//
//  1. 它写进去的是**事实**，不是伪造。触发条件卡得很死：记录必须已经存在、
//     必须有真实的 r_kyc 证件号密文、姓名还要与渠道核验通过的姓名一致。
//     满足这三条时，"这个人确实通过了实名核验"就是真的，写 r_status=true 没有编造。
//     （担心的是反过来：往档案里注入没有依据的结论。这里恰恰被三道条件挡住了。）
//
//  2. **它是现在唯一能把遗留记录推到终态的路。** 两个人工入口都没了，
//     库里若还躺着 r_status=false 的老记录，就永远停在"审核中"。
//     一张为了"以后查历史"而保留的档案，把已经认证的人记成"审核中"，
//     恰恰是最坏的一种历史记录——查出来是错的。
//
//  3. 成本是零：只 UPDATE 已存在的行、从不新建，任何失败只记日志不影响主流程
//     （见下面 syncUserRealVerified 的实现与注释）。删掉它省不下任何东西，
//     还要顺带删掉三个已经跑通的回归测试。
//
//  4. 万一以后个人实名要复活（老板保留数据本就是给这种可能留门），
//     档案已经是一致的，不需要再补一个回填任务。
//
// 反方意见记在这里免得以后再论一遍：r_status 语义上是"管理员人工审批通过"，
// 现在没有管理员点过，机器代签了。这条成立，但被第 1 点抵消——
// 渠道核验对「姓名+证件号是否本人」的结论比人工肉眼审批更强，
// 不是降级替代，是升级替代。
//
// ============ 为什么姓名对不上就不同步 ============
//
// 渠道核验的结论绑定的是「certName + certNo 这一对」。如果 real 表里躺的是另一个
// 姓名（用别人的材料提交过，或提交时打错了），把它标成已实名等于用 B 的核验结果
// 给 A 的材料背书；而且同样会撞上 SubmitRealApply 的锁死分支，用户再也改不回来。
// 这种情况留给人工（管理端 UpdateRealStatus 仍可处置），并在日志里写清两边的姓名。

import (
	"context"
	"strings"
	"unicode"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// syncUserRealVerified 把租户所属用户（tenants.user_id）的个人实名记录置为已通过。
//
// 只在**渠道核验通过**时调用；不通过 / 未出结论一律不碰这张表。
// 任何失败都只记日志、不返回错误：租户实名已经认证成功了，不能因为这一步把整个
// 认证流程判失败让用户重来（重来 = 再花一次 initialize 的钱）。日志级别取 Error/Warn
// 而不是 Debug，就是为了"同步失败要能看出来"。
func syncUserRealVerified(ctx context.Context, tenantID int64, certName string) {
	if globals.DB == nil || globals.DB.Pool == nil || tenantID <= 0 {
		return
	}
	want := normalizeName(certName)

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT r.r_id, r.r_name, r.r_status, COALESCE(octet_length(r.r_kyc), 0)
		  FROM real r
		  JOIN tenants t ON t.user_id = r.r_user_id
		 WHERE t.id = $1 AND t.deleted_at IS NULL AND r.deleted_at IS NULL
		 ORDER BY r.r_id`, tenantID)
	if err != nil {
		hlog.CtxErrorf(ctx, "realname: 同步个人实名失败(查记录), tenant_id=%d: %v", tenantID, err)
		return
	}
	type row struct {
		id     int64
		name   string
		status bool
		kycLen int
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name, &r.status, &r.kycLen); err != nil {
			rows.Close()
			hlog.CtxErrorf(ctx, "realname: 同步个人实名失败(扫描), tenant_id=%d: %v", tenantID, err)
			return
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		hlog.CtxErrorf(ctx, "realname: 同步个人实名失败(遍历), tenant_id=%d: %v", tenantID, err)
		return
	}

	if len(list) == 0 {
		// 不建记录，理由见文件头。这不是错误，但要留痕：老板问"为什么没同步"时能查到。
		hlog.CtxWarnf(ctx, "realname: 租户 %d 渠道核验已通过，但其用户没有个人实名记录，"+
			"不凭空创建（r_kyc 需要全量证件号密文，渠道路径只有掩码）", tenantID)
		return
	}

	var updated int
	for _, r := range list {
		switch {
		case r.status:
			continue // 已经是通过，不重复写
		case r.kycLen == 0 || strings.TrimSpace(r.name) == "":
			hlog.CtxWarnf(ctx, "realname: 租户 %d 渠道核验已通过，但个人实名记录 r_id=%d 是空占位"+
				"（无姓名或无证件密文），不置为已通过，等用户补交材料", tenantID, r.id)
			continue
		case normalizeName(r.name) != want:
			hlog.CtxWarnf(ctx, "realname: 租户 %d 渠道核验通过的姓名与个人实名记录 r_id=%d 不一致"+
				"（渠道=%q 记录=%q），不同步，留给管理端人工处置", tenantID, r.id, certName, r.name)
			continue
		}
		// 只翻 r_status 这一位：r_name/r_kyc 是用户自己提交的材料，
		// 渠道给的是「结论」不是「材料」；而且 r_name 是 varchar(10)，
		// 而 validateCert 允许最长 32 字的姓名，直接回写会 22001 报错把同步打挂。
		// 显式 Set updated_at：AUTO_MIGRATE=false 的环境没有触发器（见 CLAUDE.md）。
		ct, err := globals.DB.Pool.Exec(ctx,
			`UPDATE real SET r_status = TRUE, updated_at = NOW()
			  WHERE r_id = $1 AND deleted_at IS NULL AND r_status = FALSE`, r.id)
		if err != nil {
			hlog.CtxErrorf(ctx, "realname: 同步个人实名失败(更新), tenant_id=%d r_id=%d: %v",
				tenantID, r.id, err)
			continue
		}
		updated += int(ct.RowsAffected())
	}
	if updated > 0 {
		hlog.CtxInfof(ctx, "realname: 租户 %d 渠道核验通过，已同步 %d 条个人实名记录为已实名",
			tenantID, updated)
	}
}

// normalizeName 姓名归一化后再比对：去掉所有空白（含中文全角空格）并统一大小写。
// 少数民族姓名的间隔符（·/•/‧）写法五花八门，也一并抹平，避免因为一个点号
// 把本该同步的记录判成"姓名不一致"。
func normalizeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsSpace(r) {
			continue
		}
		switch r {
		case '\u00b7', '\u2022', '\u2027', '\u30fb', '.': // \u00b7 \u2022 \u2027 \u30fb .
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
