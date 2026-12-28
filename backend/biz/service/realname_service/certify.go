package realname_service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// StartResult 发起在线核验的结果。
type StartResult struct {
	// CertifyURL 用户需要跳转过去完成核验的地址。
	CertifyURL string `json:"certify_url"`
	// VerificationId 本次核验流水 ID。
	VerificationId int64 `json:"verification_id"`
	// Reused 为真表示复用了窗口内已存在的核验单（没有再次调用计费接口）。
	Reused bool `json:"reused"`
	// FeeCharged 本次实际向租户收取的服务费（元，"0.00" 表示免费）。
	FeeCharged string `json:"fee_charged"`
}

// Start 发起一次在线实名核验，返回 H5 跳转地址。
//
// wantProvider 指定用哪家渠道插件；留空用当前启用的默认那家（EnabledProviders 的第一个）。
// 指定了但那家没注册/没启用 → ErrUnknownProvider，不静默回落到别家：
// 用户选的是 A，平台却拿 B 去核验并从余额扣钱，属于擅自替换服务。
//
// 幂等/防重复扣费：窗口内已有进行中的核验单时直接复用其 certify_id 重建跳转链接，
// 不再调 initialize（那一步按次真实扣费）。
//
// 收费：超出插件配置的免费次数后，每次**新建**核验单向租户余额收一笔服务费。
// 顺序是「先判次数 → 先扣费 → 再 initialize」，余额不足直接 ErrInsufficientBalance
// 返回，绝不调 initialize —— 否则平台白花那 1 元。复用路径在上一步就返回了，不收费。
// 详见 fee.go 的包内说明。
func Start(ctx context.Context, tenantID int64, wantProvider, certName, certNo, returnURL string) (*StartResult, error) {
	if tenantID <= 0 {
		return nil, ErrNoPending
	}
	rp, provider, ok := PluginFor(wantProvider)
	if !ok {
		// 一家都没启用 → ErrNoPlugin（引导走人工）；指定的那家不可用 → ErrUnknownProvider
		if strings.TrimSpace(wantProvider) != "" && len(EnabledProviders()) > 0 {
			return nil, ErrUnknownProvider
		}
		return nil, ErrNoPlugin
	}
	if err := validateCert(certName, certNo); err != nil {
		return nil, err
	}
	// 加密必须在扣费/调渠道**之前**做成功：加密器没配就直接拒绝，
	// 否则会出现"钱扣了、渠道调了、全量号却没留存"的不可补救状态
	// （证件号只在这一次请求里存在，返回后就再也拿不到了）。
	certNoEnc, err := encryptCertNo(certNo)
	if err != nil {
		hlog.CtxErrorf(ctx, "realname: 证件号加密不可用，拒绝发起核验, tenant_id=%d: %v", tenantID, err)
		return nil, err
	}

	// 0) 锁内完成一切读-改-写，锁外才调外部网关。见 prepareCertify。
	prep, err := prepareCertify(ctx, tenantID, provider, rp, certName, certNo, certNoEnc)
	if err != nil {
		return nil, err
	}
	if prep.reuse != nil {
		return prep.reuse, nil
	}

	// 3) 新建核验单。**这一步在锁外**：它是一次外部 HTTP 调用，
	// 支付宝那边慢一次就是几秒，握着 advisory lock 等它意味着同一租户的
	// 后续请求在这几秒里全部拿不到锁 —— 而这段等待完全没有必要，
	// 上面已经用 status=2 把闸门关上了。
	init, err := rp.Initialize(ctx, plugin.RealNameInitRequest{
		OuterOrderNo: prep.outerNo,
		CertName:     certName,
		CertNo:       certNo,
		ReturnURL:    returnURL,
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "realname: initialize 失败, tenant_id=%d: %v", tenantID, err)
		rollbackCertify(ctx, tenantID, prep)
		return nil, fmt.Errorf("发起实名核验失败: %w", err)
	}

	// 回填 certify_id：占位行是在锁内先建的（见 prepareCertify），
	// 渠道返回之后才知道 certify_id 是什么。
	if _, err := globals.DB.Pool.Exec(context.WithoutCancel(ctx), `
		UPDATE real_name_verifications SET certify_id = $2, updated_at = NOW()
		 WHERE id = $1`, prep.vid, init.CertifyID); err != nil {
		// 单据已经在渠道侧建了（钱已经花了），本地对不上号必须显式报错并留日志，
		// 否则这笔调用就成了查无对证的黑洞。不回滚：钱确实花了。
		hlog.CtxErrorf(ctx, "realname: 回填 certify_id 失败(需人工核对), tenant_id=%d vid=%d certify_id=%s: %v",
			tenantID, prep.vid, init.CertifyID, err)
		return nil, fmt.Errorf("核验单落库失败: %w", err)
	}

	u, err := rp.CertifyURL(ctx, init.CertifyID)
	if err != nil {
		return nil, fmt.Errorf("生成核验跳转地址失败: %w", err)
	}
	return &StartResult{CertifyURL: u, VerificationId: prep.vid, FeeCharged: money.Format(prep.fee)}, nil
}

// certifyPrep 锁内阶段的产物，交给锁外的外部调用使用。
type certifyPrep struct {
	// reuse 非空表示走了复用路径，调用方直接返回它，不再调渠道。
	reuse *StartResult

	outerNo    string
	fee        decimal.Decimal
	splits     []feeSplit
	vid        int64 // 占位核验单 id（certify_id 待回填）
	prevStatus int16 // 发起前的租户实名状态，失败时回滚用
}

// prepareCertify 是发起流程的**临界区**：拿 advisory lock → 查状态 → 查复用 →
// 判免费次数 → 扣费 → 建占位单 → 置审核中 → 放锁。
//
// 为什么这些必须串行：整段都是"读一个计数再据此写"。两个并发请求会各自读到
// 同一个 used 次数、各自扣一次费、各自在渠道建一张单 —— 用户点两下按钮就被收两次钱。
//
// 为什么用会话级 advisory lock 而不是一个大事务（含 SELECT ... FOR UPDATE）：
// fee.go 文件头写死了「扣费事务不能跨 initialize」——否则 asset_accounts 的行锁
// 被外部网关的响应时间绑架，出账定时任务会堵在锁队列上。advisory lock 只占
// 一条池连接、不锁任何业务行。锁键的取法与 billing_engine 的任务锁同款。
//
// 为什么 Initialize 挪到锁外：它是外部 HTTP 调用，握着锁等它是把同一租户的
// 串行窗口拉长到网关的响应时间。锁只需要覆盖到「把 status 推成 2 并建好占位单」
// 为止——之后的闸门由 status=2 + 占位单本身承担：
//
//   - 后到的请求在锁内读到 status=2，且能查到那张占位单（reusablePending
//     不认空 certify_id，所以这里单独查一次"发起中"的占位单），直接
//     ErrCertifyInProgress 返回，不会二次扣费；
//   - 占位单带 created_at，卡死的（网关超时后进程死了）会随复用窗口自然过期，
//     不会把租户永久锁死——这正是原来那版注释里担心的"状态永远停在 2"。
//
// 锁里的每一步都用 conn 这一条连接，不再去连接池另取：取连接没有时限，几个租户同时发起、
// 各占着一条又等第二条，会把整个连接池卡死。
func prepareCertify(ctx context.Context, tenantID int64, provider string, rp plugin.RealNamePlugin,
	certName, certNo string, certNoEnc []byte) (*certifyPrep, error) {

	// 扣了费、单没建成时退钱：等 conn 还回去以后再退（defer 后进先出），建单失败可能就是这条连接断了。
	var refund func()
	defer func() {
		if refund != nil {
			refund()
		}
	}()
	conn, err := globals.DB.Pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("发起实名核验失败: %w", err)
	}
	defer conn.Release()
	lockKey := certifyLockKey(tenantID)
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, lockKey).Scan(&locked); err != nil {
		return nil, fmt.Errorf("发起实名核验失败: %w", err)
	}
	if !locked {
		// 同一租户的另一个请求正在发起中。等它（阻塞式 pg_advisory_lock）等于把
		// 连接池挂在外部网关上，不如直接告诉用户"处理中"，让他刷新看结果。
		hlog.CtxWarnf(ctx, "realname: 该租户已有发起中的核验请求，拒绝并发发起, tenant_id=%d", tenantID)
		return nil, ErrCertifyInProgress
	}
	defer func() {
		if _, uerr := conn.Exec(context.WithoutCancel(ctx),
			`SELECT pg_advisory_unlock($1)`, lockKey); uerr != nil {
			hlog.CtxErrorf(ctx, "realname: advisory unlock 失败, tenant_id=%d: %v", tenantID, uerr)
		}
	}()

	// 状态闸门读在锁内，读到的就是本次要据以决策的最终状态。
	var curStatus int16
	if err := conn.QueryRow(ctx,
		`SELECT real_name_status FROM tenants WHERE id = $1 AND deleted_at IS NULL`,
		tenantID).Scan(&curStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNoPending
		}
		return nil, err
	}
	if curStatus == TenantRealNameVerified {
		// 已经认证过了还发起，只会白扣一次服务费
		return nil, ErrAlreadyVerified
	}

	// 1) 能复用就复用，省一次计费调用（没调 initialize = 平台没成本 = 不向租户收费）
	//
	// 「审核中」的租户绝大多数会在这里直接返回旧单的跳转链接，不进扣费分支。
	// 复用不了才继续新建：审核中一律硬拒会把"渠道那边超时/用户中途放弃、
	// 状态永远停在 2"的租户彻底锁死，他们连人工审批的材料都还没提交。
	if pending, perr := reusablePending(ctx, conn, tenantID, provider); perr == nil && pending != nil {
		if u, uerr := rp.CertifyURL(ctx, pending.CertifyId); uerr == nil && u != "" {
			return &certifyPrep{reuse: &StartResult{
				CertifyURL: u, VerificationId: pending.Id, Reused: true,
				FeeCharged: money.Format(decimal.Zero),
			}}, nil
		}
		// 重建链接失败不算致命，继续走新建流程
		hlog.CtxWarnf(ctx, "realname: 复用核验单失败, tenant_id=%d certify_id=%s", tenantID, pending.CertifyId)
	}

	// 1.5) 有没有"另一个请求刚放了锁、正在调渠道"的占位单？
	//
	// 这是把 Initialize 挪到锁外之后新出现的窗口：A 放锁 → A 调渠道（几秒）→
	// B 拿到锁。B 看到的 status 已经是 2，但 reusablePending 查不到 A 的单子
	// （certify_id 还没回填）。没有这一步，B 会照常扣一次费、再建一张单。
	if inflight, ierr := inflightCertify(ctx, conn, tenantID, provider); ierr == nil && inflight {
		hlog.CtxWarnf(ctx, "realname: 该租户已有发起中的核验单，拒绝并发发起, tenant_id=%d", tenantID)
		return nil, ErrCertifyInProgress
	}

	prep := &certifyPrep{outerNo: newOuterOrderNo(), prevStatus: curStatus}

	// 2) 收费判定 + 扣费，必须在 initialize 之前完成
	prep.fee, err = nextCertifyFee(ctx, conn, tenantID, provider)
	if err != nil {
		return nil, err
	}
	if prep.fee.IsPositive() {
		prep.splits, err = chargeCertifyFee(ctx, conn, tenantID, prep.fee, prep.outerNo)
		if err != nil {
			// 余额不足：直接拒绝，一步都不往下走
			if errors.Is(err, ErrInsufficientBalance) {
				hlog.CtxWarnf(ctx, "realname: 余额不足，拒绝发起核验, tenant_id=%d fee=%s",
					tenantID, money.Format(prep.fee))
				return nil, err
			}
			hlog.CtxErrorf(ctx, "realname: 服务费扣费失败, tenant_id=%d fee=%s: %v",
				tenantID, money.Format(prep.fee), err)
			return nil, fmt.Errorf("实名核验服务费扣费失败: %w", err)
		}
	}

	// 2.5) 建占位核验单（certify_id 留空，等渠道返回后回填）。
	//
	// 先建单是为了让上面那个 inflightCertify 有东西可查 —— 闸门必须在放锁**之前**
	// 就立起来，否则它挡不住紧随其后的那个请求。
	//
	// cert_no_enc 与 cert_no_mask 同一条 INSERT 落盘：掩码给人看，密文留证。
	// 全量号到此为止，后面任何返回给调用方的结构体里都不再出现。
	if err := conn.QueryRow(ctx, `
		INSERT INTO real_name_verifications
		    (tenant_id, source, provider, outer_order_no, certify_id, cert_name, cert_no_mask, cert_no_enc, status)
		VALUES ($1, $2, $3, $4, '', $5, $6, $7, $8)
		RETURNING id`,
		tenantID, entity.RealNameVerifySourcePlugin, provider, prep.outerNo,
		certName, maskCertNo(certNo), certNoEnc, entity.RealNameVerifyStatusPending).Scan(&prep.vid); err != nil {
		hlog.CtxErrorf(ctx, "realname: 核验单落库失败, tenant_id=%d: %v", tenantID, err)
		// 钱已经扣了但单没建成，原路退回
		refund = func() {
			if rerr := refundCertifyFee(context.WithoutCancel(ctx), globals.DB.Pool, tenantID, prep.splits, prep.outerNo); rerr != nil {
				hlog.CtxErrorf(ctx, "realname: 服务费退回失败(需人工核对), tenant_id=%d outer_no=%s: %v",
					tenantID, prep.outerNo, rerr)
			}
		}
		return nil, fmt.Errorf("核验单落库失败: %w", err)
	}

	// 2.6) 租户置为「审核中」——用户此刻还没完成核验，不能置 1。
	// 这一步也在锁内：它是放锁之后那段（外部调用窗口）的并发闸门本身。
	if err := setTenantRealNameStatus(ctx, conn, tenantID, TenantRealNameReview); err != nil {
		hlog.CtxErrorf(ctx, "realname: 置审核中失败, tenant_id=%d: %v", tenantID, err)
	}
	return prep, nil
}

// inflightCertify 是否存在「已扣费、已建占位单、渠道尚未返回」的核验单。
//
// 判据是 certify_id 为空且还在复用窗口内：certify_id 一旦回填，
// 后续请求就该走 reusablePending 的复用路径，而不是被这里挡住。
// 超出窗口的空 certify_id 单是残骸（进程在调渠道时死了），不再拦人。
func inflightCertify(ctx context.Context, q querier, tenantID int64, provider string) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `
		SELECT COUNT(*) FROM real_name_verifications
		 WHERE tenant_id = $1 AND provider = $2 AND source = $3 AND status = $4
		   AND COALESCE(certify_id, '') = ''
		   AND created_at > NOW() - make_interval(secs => $5)`,
		tenantID, provider, entity.RealNameVerifySourcePlugin,
		entity.RealNameVerifyStatusPending, pendingReuseWindow.Seconds()).Scan(&n)
	return n > 0, err
}

// rollbackCertify 渠道 Initialize 失败后的回滚：退服务费、作废占位单、还原租户状态。
//
// 用 WithoutCancel：失败往往伴随请求超时（ctx 已取消），跟着取消的话
// 钱退不回去、租户永远停在"审核中"。
func rollbackCertify(ctx context.Context, tenantID int64, prep *certifyPrep) {
	bg := context.WithoutCancel(ctx)
	// 渠道没建单 = 平台没花钱，刚收的服务费必须原路退回，否则是白收租户的钱
	if rerr := refundCertifyFee(bg, globals.DB.Pool, tenantID, prep.splits, prep.outerNo); rerr != nil {
		hlog.CtxErrorf(ctx, "realname: 服务费退回失败(需人工核对), tenant_id=%d outer_no=%s: %v",
			tenantID, prep.outerNo, rerr)
	}
	// 占位单置为失败：留着它会一直挡住这个租户的重试（inflightCertify），
	// 也会让免费次数白白少一次（pluginVerifyCount 不看结果）。
	// 这里删除而不是置失败——它从未在渠道侧存在过，留一条"失败记录"
	// 只会让用户的核验历史里多出一条他没做过的事。
	if _, derr := globals.DB.Pool.Exec(bg,
		`DELETE FROM real_name_verifications WHERE id = $1 AND COALESCE(certify_id, '') = ''`,
		prep.vid); derr != nil {
		hlog.CtxErrorf(ctx, "realname: 清理占位核验单失败, tenant_id=%d vid=%d: %v", tenantID, prep.vid, derr)
	}
	// 状态还原：不是这次发起把它变成 2 的就别动（它本来就在审核中）
	if prep.prevStatus != TenantRealNameReview {
		if serr := setTenantRealNameStatus(bg, globals.DB.Pool, tenantID, prep.prevStatus); serr != nil {
			hlog.CtxErrorf(ctx, "realname: 回滚实名状态失败, tenant_id=%d: %v", tenantID, serr)
		}
	}
}

// Refresh 主动向渠道查询进行中的核验结果并回写。用户从渠道回跳后调用。
//
// 渠道还没出结论时保持「审核中」不动，返回的 Verification.Status 仍是进行中。
//
// 多渠道下的关键点：**先查出进行中的核验单，再按那条单子的 provider 取插件**。
// 反过来（先取"当前默认渠道"再按它过滤单子）在两种情况下会误判成"没有进行中的核验"：
// 用户用 A 发起后运营切了默认渠道；或者平台同时开着 A、B 而用户选的不是默认那家。
// 核验单的归属渠道是写死在行里的事实，不该被运行时的"当前默认"改写。
func Refresh(ctx context.Context, tenantID int64) (*Verification, error) {
	if tenantID <= 0 {
		return nil, ErrNoPending
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, errNoDB
	}
	pending, err := scanOne(ctx, globals.DB.Pool, `
		SELECT id, tenant_id, source, provider,
		       COALESCE(certify_id,''), COALESCE(cert_name,''), COALESCE(cert_no_mask,''),
		       status, COALESCE(reason,''), reviewed_by, finished_at, created_at
		  FROM real_name_verifications
		 WHERE tenant_id = $1 AND source = $2 AND status = $3
		   AND certify_id IS NOT NULL AND certify_id <> ''
		 ORDER BY id DESC LIMIT 1`,
		tenantID, entity.RealNameVerifySourcePlugin, entity.RealNameVerifyStatusPending)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return nil, ErrNoPending
	}
	rp, _, ok := PluginFor(pending.Provider)
	if !ok {
		// 发起时用的渠道现在被停用了：查不了结果，但不能把用户判失败。
		// 保持「审核中」，管理端人工审批那条路仍然可用。
		hlog.CtxWarnf(ctx, "realname: 核验单 %d 的渠道 %s 当前未启用，无法查询结果，保持审核中",
			pending.Id, pending.Provider)
		return nil, ErrNoPlugin
	}

	res, err := rp.Query(ctx, pending.CertifyId)
	if err != nil {
		// 渠道查询报错时**不推进状态**：保持审核中，留给管理端人工兜底。
		// 这正是"接口挂了不能把用户卡死"的落点——人工审批那条路始终可用。
		hlog.CtxErrorf(ctx, "realname: query 失败, tenant_id=%d certify_id=%s: %v", tenantID, pending.CertifyId, err)
		return nil, fmt.Errorf("查询实名核验结果失败: %w", err)
	}
	if !res.Done {
		return pending, nil
	}

	newStatus := entity.RealNameVerifyStatusPassed
	tenantStatus := TenantRealNameVerified
	if !res.Passed {
		newStatus = entity.RealNameVerifyStatusRejected
		tenantStatus = TenantRealNameFailed
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE real_name_verifications
		   SET status = $2, reason = $3, finished_at = NOW(), updated_at = NOW()
		 WHERE id = $1 AND status = $4`,
		pending.Id, newStatus, res.FailReason, entity.RealNameVerifyStatusPending); err != nil {
		return nil, err
	}
	if err := setTenantRealNameStatus(ctx, globals.DB.Pool, tenantID, tenantStatus); err != nil {
		return nil, err
	}

	// 渠道判通过：把结论同步到用户级的「个人实名」(real 表)。
	// 只在通过时同步；失败只记日志不返回错误——租户实名已经认证成功了，
	// 不能因为这一步把整个流程判失败让用户重来（重来 = 再花一次 initialize 的钱）。
	//
	// 「个人实名」的界面入口已在 2026-07 的合并中摘除，real 表转为只读历史档案，
	// 但这个同步**有意保留**：它是遗留记录唯一还能被推到终态的路，
	// 否则档案里会永远躺着一批"其实已实名、记录上还写着审核中"的错误历史。
	// 完整取舍见 user_real_sync.go 文件头的"入口没了，这个同步还留着吗"。
	if res.Passed {
		syncUserRealVerified(ctx, tenantID, pending.CertName)
	}

	pending.Status = newStatus
	pending.Reason = res.FailReason
	return pending, nil
}

// StatusView 用户端「我的实名状态」。
type StatusView struct {
	// RealNameStatus 租户实名状态：0未实名 1已实名 2审核中 3认证失败。
	RealNameStatus int16 `json:"real_name_status"`
	// PluginAvailable 平台是否启用了在线核验渠道；为 false 时前端只展示人工提交入口。
	PluginAvailable bool `json:"plugin_available"`
	// PluginTitle 默认渠道显示名（如"支付宝实名认证"）。
	// = Providers[0].Title。保留是为了不打断已经在用它的前端代码。
	PluginTitle string `json:"plugin_title,omitempty"`
	// Providers 当前可用的全部渠道（name + title），供前端渲染选择。
	//
	// 前端约定：len<=1 时**不展示选择界面**（一个选项的选择题是纯噪音，
	// 而且会让用户以为自己在做一个有后果的决定）；>=2 才出选择。
	// 当前实际恒为 1 家（微信插件按决策不注册），但契约按多家给，
	// 以后加渠道后端不用再改一次。
	Providers []ProviderInfo `json:"providers"`
	// Latest 最近一条核验流水（可为空）。
	Latest *Verification `json:"latest,omitempty"`

	// ===== 计费信息：前端必须在用户点「去认证」之前把金额说清楚，不能默默扣钱 =====

	// FreeTimes 平台给每个租户的免费渠道核验次数（插件配置 free_times）。
	FreeTimes int `json:"free_times"`
	// UsedTimes 该租户已发起过的渠道核验次数（免费额度按这个数计）。
	UsedTimes int `json:"used_times"`
	// NextFeeAmount 现在点「发起核验」会被收取的金额（元）。
	// "0.00" 表示本次免费——要么还在免费次数内，要么复用窗口内有可复用的核验单
	// （复用不调 initialize，平台没成本，所以不收费）。
	NextFeeAmount string `json:"next_fee_amount"`
}

// Status 读本地状态，不打渠道接口。
func Status(ctx context.Context, tenantID int64) (*StatusView, error) {
	out := &StatusView{
		NextFeeAmount: money.Format(decimal.Zero),
		// 非 nil 空切片：JSON 里出 [] 而不是 null，前端不用兜 null
		Providers: []ProviderInfo{},
	}
	var provider string
	rp, provider, ok := EnabledPlugin()
	if ok {
		out.PluginAvailable = true
		out.PluginTitle = rp.Manifest().Title
		out.Providers = EnabledProviders()
		out.FreeTimes, _ = feePolicy(provider)
	}
	if tenantID <= 0 {
		return out, nil
	}
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT real_name_status FROM tenants WHERE id = $1 AND deleted_at IS NULL`,
		tenantID).Scan(&out.RealNameStatus); err != nil {
		return nil, err
	}
	latest, err := latestVerification(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out.Latest = latest

	if ok {
		if n, cerr := pluginVerifyCount(ctx, globals.DB.Pool, tenantID); cerr == nil {
			out.UsedTimes = n
		}
		// 与 Start 用同一个判定函数，保证「告知的金额」和「实际扣的金额」不会分叉
		fee, ferr := nextCertifyFee(ctx, globals.DB.Pool, tenantID, provider)
		if ferr != nil {
			return nil, ferr
		}
		// 复用窗口内有可复用的核验单时 Start 会走复用路径、不收费，这里也报 0，
		// 否则会吓唬用户"要收 1 元"而实际不收
		if fee.IsPositive() {
			if pending, perr := reusablePending(ctx, globals.DB.Pool, tenantID, provider); perr == nil && pending != nil {
				fee = decimal.Zero
			}
		}
		out.NextFeeAmount = money.Format(fee)
	}
	return out, nil
}
