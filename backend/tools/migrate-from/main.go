// 从魔方财务 3.x / 魔方业务管理系统 v10 的数据库备份迁移到本系统（命令行版；后台向导调同一套 service）。
//
//	go run ./tools/migrate-from --file backup.sql.tar.gz --probe                # 只探测：来源系统、表、行数
//	go run ./tools/migrate-from --file backup.sql.tar.gz --dry-run              # 预演：不写库，出报告
//	go run ./tools/migrate-from --file backup.sql.tar.gz --operator 1 --authcode xxx --label "魔方财务 3.7.6"
//
// 幂等：每条写入都登记 migration_links，重复跑只补缺；--include-deleted 把已删除实例也导为已终止。
// 期初余额经管理端调账同一路径入账（AT + TR 双账），三表对账不受影响。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"Printf/backend_template/biz/service/migration_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"
)

func main() {
	file := flag.String("file", "", "备份文件（.sql / .sql.gz / .zip / .tar.gz）")
	system := flag.String("system", "", "来源系统：mofang3 | zjmf10（空 = 自动识别）")
	probeOnly := flag.Bool("probe", false, "只探测不导入")
	dryRun := flag.Bool("dry-run", false, "预演：不写库")
	operator := flag.Int64("operator", 1, "操作管理员 ID（调账审计用）")
	authcode := flag.String("authcode", "", "来源站点 AUTHCODE（旧密码免重设）")
	policy := flag.String("password-policy", "bridge", "bridge | reset")
	label := flag.String("label", "", "来源名称（报告与备注里显示）")
	includeDeleted := flag.Bool("include-deleted", false, "已删除/取消的实例也导为已终止实例")
	skipProducts := flag.Bool("skip-products", false, "不导入商品/价目表（实例与订单挂到占位商品，商品自行重建）")
	noOrders := flag.Bool("no-orders", false, "不导历史订单")
	noTickets := flag.Bool("no-tickets", false, "不导工单")
	noHistory := flag.Bool("no-history", false, "不导账单/流水历史")
	noBalance := flag.Bool("no-balance", false, "不入期初余额")
	noAdmins := flag.Bool("no-admins", false, "不导管理员")
	noArticles := flag.Bool("no-articles", false, "不导知识库/公告")
	currency := flag.String("currency", "CNY", "币种")
	rebuildSpecs := flag.Bool("rebuild-specs", false, "重跑时按来源重建已导入商品的规格与规格计价，并翻译这些商品下实例的规格快照")
	rollback := flag.Int64("rollback", 0, "撤回指定任务 ID 本批新建的数据（与 --file 互斥）")
	flag.Parse()
	if *rollback > 0 {
		if err := globals.Init(); err != nil {
			log.Fatalf("初始化失败: %v", err)
		}
		defer globals.Close()
		res, err := migration_service.Rollback(context.Background(), *rollback, *operator)
		if err != nil {
			var blocked *migration_service.RollbackBlockedError
			if errors.As(err, &blocked) {
				for _, b := range blocked.Check.Blockers {
					fmt.Printf("  %s %d 条：%s\n", b.Title, b.Count, strings.Join(b.Samples, " | "))
				}
			}
			log.Fatalf("撤回失败，什么都没动: %v", err)
		}
		fmt.Printf("任务 %d 已撤回：删除 %v，留着没删（后来被别的数据用上了）%v\n", *rollback, res.Deleted, res.Kept)
		return
	}
	if *file == "" {
		log.Fatal("必须指定 --file")
	}

	start := time.Now()
	probe, err := migrate.ProbeFile(*file)
	if err != nil {
		log.Fatalf("探测失败: %v", err)
	}
	sys := migrate.System(*system)
	if sys == "" {
		sys = probe.System
	}
	fmt.Printf("探测：来源=%s 表=%d 行=%d 大小=%.1fMB（跳过日志表 %.1fMB）耗时 %s\n",
		orUnknown(string(sys)), len(probe.Tables), probe.TotalRows, float64(probe.Bytes)/1048576, float64(probe.SkipBytes)/1048576, time.Since(start).Round(time.Millisecond))
	if sys == "" {
		log.Fatal("认不出来源系统，请用 --system 指定")
	}
	if *probeOnly {
		sort.Slice(probe.Tables, func(i, j int) bool { return probe.Tables[i].Rows > probe.Tables[j].Rows })
		for i, t := range probe.Tables {
			if i >= 40 {
				fmt.Printf("  …其余 %d 张表省略\n", len(probe.Tables)-40)
				break
			}
			skip := ""
			if t.Skipped {
				skip = fmt.Sprintf("  (跳过 %.1fMB)", float64(t.Bytes)/1048576)
			}
			fmt.Printf("  %-48s %8d 行%s\n", t.Name, t.Rows, skip)
		}
		return
	}

	src, err := migrate.NewSource(sys)
	if err != nil {
		log.Fatal(err)
	}
	ds, err := migrate.LoadFile(*file, src)
	if err != nil {
		log.Fatalf("读取失败: %v", err)
	}
	fmt.Printf("读取：版本=%s 客户=%d 商品=%d 实例=%d 订单=%d 账单=%d 工单=%d 上游=%d 服务器=%d\n",
		orUnknown(ds.Version), len(ds.Clients), len(ds.Products), len(ds.Hosts), len(ds.Orders), len(ds.Invoices), len(ds.Tickets), len(ds.Upstreams), len(ds.Servers))

	if err := globals.Init(); err != nil {
		log.Fatalf("初始化失败（需要可用的数据库配置）: %v", err)
	}
	defer globals.Close()

	opt := migration_service.DefaultOptions()
	opt.DryRun = *dryRun
	opt.OperatorID = *operator
	opt.AuthCode = *authcode
	opt.PasswordPolicy = *policy
	opt.IncludeDeletedHosts = *includeDeleted
	opt.ImportProducts = !*skipProducts
	opt.ImportOrders = !*noOrders
	opt.ImportTickets = !*noTickets
	opt.ImportHistory = !*noHistory
	opt.BookBalances = !*noBalance
	opt.ImportAdmins = !*noAdmins
	opt.ImportArticles = !*noArticles
	opt.Currency = *currency
	opt.RebuildProductSpecs = *rebuildSpecs
	opt.SourceLabel = *label
	if opt.SourceLabel == "" {
		opt.SourceLabel = labelOf(sys, ds.Version)
	}
	opt.Progress = func(stage string, done, total int) {
		fmt.Fprintf(os.Stderr, "\r  %-10s %d/%d", stage, done, total)
		if done == total {
			fmt.Fprintln(os.Stderr)
		}
	}
	// 正式导入也建一条任务记录：登记按 job_id 归批，之后能用 --rollback 撤回
	if !opt.DryRun {
		job, err := migration_service.CreateJob(context.Background(), *file, string(sys), opt.SourceLabel, *operator, opt)
		if err != nil {
			log.Fatalf("建任务失败: %v", err)
		}
		opt.JobID = job.ID
		fmt.Printf("任务 #%d（撤回：go run ./tools/migrate-from --rollback %d）\n", job.ID, job.ID)
		defer func() { migration_service.MarkCLIJob(context.Background(), job.ID) }()
	}
	rep, err := migration_service.Run(context.Background(), ds, opt)
	if rep != nil {
		printReport(rep)
	}
	if err != nil {
		log.Fatalf("导入中止: %v", err)
	}
}

func printReport(r *migration_service.Report) {
	mode := "导入"
	if r.DryRun {
		mode = "预演（未写库）"
	}
	fmt.Printf("\n%s完成，耗时 %s\n", mode, r.FinishedAt.Sub(r.StartedAt).Round(time.Millisecond))
	keys := make([]string, 0, len(r.Counts))
	for k := range r.Counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c := r.Counts[k]
		fmt.Printf("  %-18s 新建 %6d  复用 %6d  跳过 %6d  失败 %6d\n", k, c.Created, c.Matched, c.Skipped, c.Failed)
	}
	fmt.Printf("  期初余额入账：%d 个客户，合计 %s\n", r.BalanceCount, r.BalanceBooked)
	for _, e := range r.Endpoints {
		fmt.Printf("  新建接入点：%s（请到后台核对凭据）\n", e)
	}
	if r.IssuesTotal > 0 {
		fmt.Printf("  需要关注的记录 %d 条（显示前 %d 条）：\n", r.IssuesTotal, len(r.Issues))
		for _, is := range r.Issues {
			fmt.Printf("    [%s] %s#%d %s\n", is.Level, is.Entity, is.SrcID, is.Message)
		}
	}
}

func labelOf(sys migrate.System, version string) string {
	name := map[migrate.System]string{migrate.SystemMofang3: "魔方财务", migrate.SystemZJMF10: "魔方业务管理系统"}[sys]
	if name == "" {
		name = string(sys)
	}
	return strings.TrimSpace(name + " " + version)
}

func orUnknown(s string) string {
	if s == "" {
		return "?"
	}
	return s
}
