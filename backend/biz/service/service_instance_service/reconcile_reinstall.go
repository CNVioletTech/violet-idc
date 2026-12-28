package service_instance_service

// 重装状态机的兜底：把卡在「待开通」的实例捞回来。
//
// ReinstallVM 是**同步**的：置 status=0 → 调渠道（销毁+重建，几十秒到几分钟）
// → 复位 status=1。这中间任何一个环节断掉，实例就永久停在 status=0：
//
//   - 进程被 kill / 容器滚动更新 / 机器掉电 —— 复位那条 UPDATE 根本没执行；
//   - 渠道调用返回了，但数据库这一刻恰好连不上 —— 三次重试全失败；
//   - 渠道调用报错 —— 按设计**故意**停在 Pending + reinstall_failed，
//     因为"已销毁但没建回来"和"根本没动手"从错误里区分不出来，
//     自动改回运行中就是在撒谎。
//
// 前两种要自动复位，第三种要人工介入。两种都必须有人知道，所以都打 alert：
// 卡住的实例在用户那边的表现是"控制台上什么都点不了、也不知道为什么"，
// 而这类工单在没有告警的情况下只会以客诉的形式到达。
//
// 挂接：这是个导出的对账函数，需要由定时任务按分钟级调用
// （internal/app 的任务注册不在本文件的改动范围内）。

import (
	"context"
	"errors"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// reinstallStuckAfter 超过这个时长仍停在「待开通」就认定是残留。
//
// 15 分钟：PVE 全量克隆一块 40G 盘在普通 SATA 上要几分钟，加上模板拉取和
// 开机等待，正常重装的上界大约在 10 分钟量级。取 15 分钟是为了不误伤
// 一次真的很慢、但还在跑的重装 —— 误复位的代价（把正在重建的实例标成运行中）
// 比晚 5 分钟发现要大。
const reinstallStuckAfter = 15 * time.Minute

// reinstallScenario alert 场景标签。
//
// 不登记进 pkg/alert 的常量表：那张表是资金场景的，这里是资源状态残留，
// 混在一起会让"资金关键路径失败"这个指标失去它原本的告警语义。
const reinstallScenario = "reinstall_stuck"

// reconcileBatchLimit 单轮处理上限（直接拼进 SQL，故为字面量常量）。
//
// 一次批量事故能让待处理集合瞬间涨到上万行：不封顶的话，A 支路那条 UPDATE
// 会一次性锁住全部行、B 支路会一次刷出上万条告警。分批处理，下一轮接着来。
const reconcileBatchLimit = "200"

// reinstallAlertDedupTTL 重装告警的去重窗口（键前缀由 alert.Dedup 统一加）。
const reinstallAlertDedupTTL = time.Hour

// markReinstallResult 执行一条重装收尾 UPDATE，失败重试 3 次。
//
// 两点与普通 Exec 不同：
//
//  1. 不用请求 ctx。收尾发生在一次几分钟的同步调用之后，用户多半已经关掉页面
//     （HTTP 连接断开 → ctx 取消）。跟着取消的话，机器重装好了、库里还写着
//     "待开通"，用户彻底点不动。用 WithoutCancel 保留 trace 信息但摘掉取消信号。
//  2. 重试。这条 UPDATE 是整个流程里唯一把状态带回终态的写，一次瞬时抖动
//     （连接池被打满、主从切换）就把实例留在中间态，代价远大于多试两次。
//
// 三次都失败也不阻塞调用方：ReconcileReinstall 会在 15 分钟后兜底。
func markReinstallResult(ctx context.Context, siID int64, sql, what string, args ...any) {
	bg := context.WithoutCancel(ctx)
	params := append([]any{siID}, args...)
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		execCtx, cancel := context.WithTimeout(bg, 5*time.Second)
		tag, err := globals.DB.Pool.Exec(execCtx, sql, params...)
		cancel()
		if err == nil {
			if tag.RowsAffected() == 0 {
				// 状态已经不是「待开通」了：期间实例被退订/暂停，或对账任务先复位了。
				// 不是错误，但要留痕——它意味着这次重装的收尾没有落到预期的行上。
				hlog.CtxWarnf(ctx, "vmextras: %s si=%d 未命中（状态已被改动）", what, siID)
			}
			return
		}
		lastErr = err
		if attempt < 3 {
			time.Sleep(time.Duration(attempt) * 300 * time.Millisecond)
		}
	}
	alert.Moneyf(ctx, reinstallScenario,
		"实例 %d 重装收尾(%s)三次写库均失败，实例可能卡在待开通: %v", siID, what, lastErr)
	markReinstallMarkFailed(bg, siID, what, lastErr)
}

// markReinstallMarkFailed 收尾写库彻底失败后，在实例上打一个 reinstall_mark_failed。
//
// 这个标记是给 ReconcileReinstall 的 A 支路看的：A 支路会把"超时还停在待开通"的
// 实例**自动复位为运行中**，依据是"收尾 UPDATE 没跑成 = 进程死了 = 机器多半是好的"。
// 但收尾三次写库失败是另一回事 —— 那说明渠道调用**已经返回过结果**，而那个结果
// （成功还是失败）恰恰是我们没能记下来的。这种实例自动复位成"运行中"就是在撒谎：
// 如果渠道那边其实是失败的，用户会看到一台状态正常、实际根本不存在的机器。
//
// 打上标记之后 A 支路跳过它，由 B 支路（或值班）人工核对渠道侧真实状态。
//
// 这一次写入是**独立的最后一次尝试**，不复用上面的重试循环：
// 上面三次失败很可能是同一个瞬时故障（连接池打满、主从切换），
// 这里换一条新连接、单独一个超时再试一次，往往就成了。
// 再失败也只能记日志 —— 库都写不进去，没有别的地方可留痕。
func markReinstallMarkFailed(bg context.Context, siID int64, what string, cause error) {
	execCtx, cancel := context.WithTimeout(bg, 5*time.Second)
	defer cancel()
	if _, err := globals.DB.Pool.Exec(execCtx, `
		UPDATE service_instances
		   SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object(
		           'reinstall_mark_failed', 'true',
		           'reinstall_mark_failed_at', to_char(NOW(), 'YYYY-MM-DD HH24:MI:SS'),
		           'reinstall_mark_failed_what', $2::text,
		           'reinstall_mark_failed_reason', $3::text),
		       updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL`,
		siID, what, errText(cause)); err != nil {
		hlog.CtxErrorf(bg, "reconcile reinstall: 打 reinstall_mark_failed 也失败 si=%d: %v", siID, err)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ReconcileReinstall 扫两类需要人管的重装残留：
//
//	A. status=0 且 reinstalling_at 超过 15 分钟 —— 进程中途死了，自动复位为运行中；
//	   转售渠道能问到真实结果，不盲目复位，见 settleReinstalls；
//	B. extra.reinstall_failed = true —— 渠道侧失败，只告警，不自动改状态。
//
// A 类自动复位的依据：能走到打 reinstalling_at 这一步说明实例原本是 status=1，
// 而复位那条 UPDATE 没执行意味着渠道调用要么没返回、要么返回后进程就没了。
// 前者机器多半没动（PVE 的 clone 是原子任务），后者机器已经好了。两种都该是 1。
// 复位后立即告警，让人去核对一遍渠道侧的实际状态——自动复位是为了让用户
// 能继续操作，不是为了掩盖这次异常。
//
// 返回 (复位数, 失败态数)，供调用方记日志/打指标。
func ReconcileReinstall(ctx context.Context) (reset int, failed int) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, 0
	}

	// A. 超时未复位。
	//
	// 时间比较用字符串而不是 ::timestamptz 转换：reinstalling_at 是
	// to_char(NOW(), 'YYYY-MM-DD HH24:MI:SS') 写进去的定宽格式，字典序等于时间序，
	// 而一旦某行的值被别处写坏，cast 会让**整条查询**报错（Postgres 不保证
	// WHERE 各条件的求值顺序，加正则守卫也拦不住），对账任务就此全盘停摆。
	//
	// reinstall_mark_failed 的行必须排除：那是"渠道已返回、但结果没写进库"的实例
	// （见 markReinstallMarkFailed），机器到底建没建回来没人知道，
	// 自动复位成运行中就是把一台可能不存在的机器标成正常。留给人工。
	//
	// LIMIT 200：一次批量事故（渠道整体故障、一轮滚动更新打断上百次重装）会让
	// 这条 UPDATE 一次锁住成千上万行，同时刷出同样多条告警。分批复位，
	// 下一轮继续 —— 对账任务是分钟级跑的，慢几轮无所谓，把库锁死才是事故。
	//
	// 能去问结果的（转售渠道）先问，这里不碰：见 settleReinstalls。
	asked := settleReinstalls(ctx)
	cutoff := "to_char(NOW() - make_interval(mins => $2), 'YYYY-MM-DD HH24:MI:SS')"
	rows, err := globals.DB.Pool.Query(ctx, `
		UPDATE service_instances
		   SET status = $1,
		       extra = COALESCE(extra, '{}'::jsonb) - 'reinstalling_at',
		       updated_at = NOW()
		 WHERE id IN (
		       SELECT id FROM service_instances
		        WHERE status = $3
		          AND deleted_at IS NULL
		          AND extra->>'reinstalling_at' IS NOT NULL
		          AND extra->>'reinstalling_at' < `+cutoff+`
		          AND extra->>'reinstall_failed' IS DISTINCT FROM 'true'
		          AND extra->>'reinstall_mark_failed' IS NULL
		          AND NOT (id = ANY($4))
		        ORDER BY id
		        LIMIT `+reconcileBatchLimit+`)
		RETURNING id, extra->>'reinstalling_at'`,
		repo.ServiceInstanceStatusActive, int(reinstallStuckAfter.Minutes()),
		repo.ServiceInstanceStatusPending, asked)
	if err != nil {
		hlog.CtxErrorf(ctx, "reconcile reinstall: 扫描超时重装失败: %v", err)
	} else {
		for rows.Next() {
			var id int64
			var since string
			if serr := rows.Scan(&id, &since); serr != nil {
				continue
			}
			reset++
			// 与 B 支路同一套去重（按实例 1 小时一条）：这条 UPDATE 只返回本轮真正被
			// 复位的行，正常情况下一台机器只会命中一次，但一台反复卡住的机器
			// （渠道侧真的坏了）会每轮都被复位一次并告警一次，同样能刷爆告警通道。
			if !shouldAlertReinstall(ctx, "reinstall_stuck", id) {
				continue
			}
			alert.Moneyf(ctx, reinstallScenario,
				"实例 %d 自 %s 起卡在重装中超过 %v，已自动复位为运行中，请核对渠道侧实际状态",
				id, since, reinstallStuckAfter)
		}
		rows.Close()
	}

	// B. 渠道侧失败、停在待开通等人工处置的。
	//
	// 这类实例在人工介入前一直查得出来，而对账任务是分钟级跑的：
	// 不去重的话，一台坏机器每分钟一条告警，一晚上几百条 —— 告警通道被自己刷爆，
	// 真正的新问题淹在里面没人看见。按实例 SetNX 1 小时：同一台机器一小时最多
	// 提醒一次，既不会被遗忘（值班交接后仍会再响），也不会形成噪声。
	frows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, COALESCE(extra->>'reinstall_failed_at', ''),
		       COALESCE(extra->>'reinstall_failed_reason', '')
		  FROM service_instances
		 WHERE deleted_at IS NULL
		   AND extra->>'reinstall_failed' = 'true'
		 ORDER BY id
		 LIMIT `+reconcileBatchLimit)
	if err != nil {
		hlog.CtxErrorf(ctx, "reconcile reinstall: 扫描重装失败实例失败: %v", err)
		return reset, failed
	}
	defer frows.Close()
	for frows.Next() {
		var id int64
		var at, reason string
		if serr := frows.Scan(&id, &at, &reason); serr != nil {
			continue
		}
		failed++
		if !shouldAlertReinstall(ctx, "reinstall_failed", id) {
			continue
		}
		alert.Moneyf(ctx, reinstallScenario,
			"实例 %d 重装失败(%s)后停在待开通，需人工核对渠道侧资源: %s", id, at, reason)
	}
	return reset, failed
}

// shouldAlertReinstall 同一实例、同一支路的重装告警一小时最多发一次。
//
// 去重逻辑本身收在 alert.Dedup（SetNX + fail-open，见该函数注释）；
// 这里只负责拼键。kind 把两条支路分开：A 支路（卡住已复位）和 B 支路
// （渠道侧失败待人工）说的是不同的事，共用一个键会让先响的那条把另一条静音一小时。
func shouldAlertReinstall(ctx context.Context, kind string, siID int64) bool {
	return alert.Dedup(ctx, kind+":"+strconv.FormatInt(siID, 10), reinstallAlertDedupTTL)
}

const (
	// reinstallGiveUpAfter 转售渠道一直问不到结果的，多久之后按失败处理（停下来等人工）。
	reinstallGiveUpAfter = time.Hour
	// reinstallAskLimit 一轮最多问几台：每台一两次上游请求，问不完的下一轮接着问。
	reinstallAskLimit = 20
	reinstallAskWait  = 10 * time.Second
)

// settleReinstalls 重装超时还没收尾、而渠道能再问一次结果的（plugin.ReinstallSettler）：按问到的结果收尾。
//
// 上游自己最多要装 14 分钟，它中途重启还要再等十几分钟才复位；本站等不到就当失败的话，会把一台好机器锁住，
// 当成功又可能是假的。返回这类实例的全部编号（含这一轮没问到、还没结果的），A 支路跳过它们。
func settleReinstalls(ctx context.Context) []int64 {
	asked := []int64{} // 不能是 nil：nil 传进 SQL 是 NULL，会让 A 支路一行都选不到
	type stuck struct {
		id      int64
		overdue bool
	}
	var list []stuck
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, extra->>'reinstalling_at' < to_char(NOW() - make_interval(mins => $3), 'YYYY-MM-DD HH24:MI:SS')
		  FROM service_instances
		 WHERE status = $1 AND deleted_at IS NULL
		   AND extra->>'reinstalling_at' < to_char(NOW() - make_interval(mins => $2), 'YYYY-MM-DD HH24:MI:SS')
		   AND extra->>'reinstall_failed' IS DISTINCT FROM 'true'
		   AND extra->>'reinstall_mark_failed' IS NULL
		 ORDER BY id`,
		repo.ServiceInstanceStatusPending, int(reinstallStuckAfter.Minutes()), int(reinstallGiveUpAfter.Minutes()))
	if err != nil {
		hlog.CtxErrorf(ctx, "reconcile reinstall: 查等结果的重装失败: %v", err)
		return asked
	}
	for rows.Next() {
		var s stuck
		if rows.Scan(&s.id, &s.overdue) == nil {
			list = append(list, s)
		}
	}
	rows.Close()

	n := 0
	for _, s := range list {
		si := repo.NewServiceInstanceRepo().FindByID(ctx, s.id)
		if si == nil {
			continue
		}
		name, ext, endpointID, ok := resolveProvisioner(ctx, si)
		if !ok {
			continue
		}
		pp, _ := globals.ProvisionerPluginForExisting(ctx, name, endpointID)
		settler, ok := pp.(plugin.ReinstallSettler)
		if !ok {
			continue
		}
		asked = append(asked, s.id)
		if n++; n > reinstallAskLimit {
			continue
		}
		askCtx, cancel := context.WithTimeout(ctx, reinstallAskWait)
		res, err := settler.ReinstallOutcome(askCtx, plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: ext})
		cancel()
		switch {
		case err == nil:
			writeReinstalled(ctx, si, res, "")
			hlog.CtxInfof(ctx, "reconcile reinstall: 实例 %d 问到结果，重装已完成", s.id)
		case !errors.Is(err, plugin.ErrReinstallUnsettled):
			markReinstallFailed(ctx, s.id, err.Error())
		case s.overdue:
			markReinstallFailed(ctx, s.id, "上游一直没有给出重装结果")
		}
	}
	return asked
}
