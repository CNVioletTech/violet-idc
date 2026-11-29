// 存量客户导入：从 WHMCS / 魔方财务 / 通用 CSV 导入客户到本系统。
//
//	go run ./tools/import --file clients.csv --format whmcs [--dry-run] [--operator 1]
//
// 每行建 用户 + 租户 + 现金资产账户，余额通过资产调整入账（走与管理端调账
// 完全相同的 repo 路径：AT + TR 双账齐全，不破坏三表对账）。
//
// 幂等：按 username 判重，已存在的行跳过（不更新、不重复入余额）。
// 导入用户的密码为随机值（不可登录），需通过找回密码/管理员重置后使用。
//
// 列名不区分大小写，按别名自动匹配：
//
//	username ← username / 用户名（whmcs 格式缺省用 email 作登录名）
//	email    ← email / email address / 邮箱
//	phone    ← phone / phonenumber / phone number / mobile / 手机号
//	company  ← companyname / company name / company / 公司 / 公司名称
//	balance  ← balance / credit / money / 余额
//	name     ← name / 姓名（whmcs 用 first name + last name 拼接）
package main

import (
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/password"

	"github.com/jackc/pgx/v5/pgxpool"
)

var colAliases = map[string][]string{
	"username":  {"username", "用户名", "登录名"},
	"email":     {"email", "email address", "邮箱", "电子邮箱"},
	"phone":     {"phone", "phonenumber", "phone number", "mobile", "手机号", "电话"},
	"company":   {"companyname", "company name", "company", "公司", "公司名称"},
	"balance":   {"balance", "credit", "money", "余额"},
	"name":      {"name", "姓名", "客户名称"},
	"firstname": {"first name", "firstname"},
	"lastname":  {"last name", "lastname"},
}

// row 一条待导入客户。
type row struct {
	Username, Email, Phone, Company, DisplayName, Balance string
}

func main() {
	file := flag.String("file", "", "CSV 文件路径（必填，UTF-8，首行为表头）")
	format := flag.String("format", "generic", "来源格式: generic | whmcs | mofang")
	dryRun := flag.Bool("dry-run", false, "只解析与校验，不写库")
	operator := flag.Int64("operator", 1, "余额入账的操作管理员 ID（审计追溯用）")
	flag.Parse()
	if *file == "" {
		log.Fatal("必须指定 --file")
	}

	rows, err := parseCSV(*file, *format)
	if err != nil {
		log.Fatalf("解析失败: %v", err)
	}
	fmt.Printf("解析到 %d 条客户记录（format=%s）\n", len(rows), *format)
	if *dryRun {
		for i, r := range rows {
			if i >= 10 {
				fmt.Printf("...（其余 %d 条省略）\n", len(rows)-10)
				break
			}
			fmt.Printf("  %-24s email=%-28s phone=%-14s company=%-16s balance=%s\n",
				r.Username, r.Email, r.Phone, r.Company, r.Balance)
		}
		fmt.Println("dry-run：未写库")
		return
	}

	if err := globals.Init(); err != nil {
		log.Fatalf("初始化失败（需要可用的数据库配置）: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	db := globals.DB.Pool

	imported, skipped, failed := 0, 0, 0
	for _, r := range rows {
		switch importOne(ctx, db, r, *operator) {
		case "imported":
			imported++
		case "skipped":
			skipped++
		default:
			failed++
		}
	}
	fmt.Printf("完成：导入 %d，已存在跳过 %d，失败 %d\n", imported, skipped, failed)
	if imported > 0 {
		fmt.Println("提示：导入用户的密码为随机值，需管理员重置或用户走找回密码。")
	}
}

// parseCSV 读取并映射列。
func parseCSV(path, format string) ([]row, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rd := csv.NewReader(f)
	rd.FieldsPerRecord = -1
	records, err := rd.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, fmt.Errorf("文件为空或缺少表头")
	}
	// 表头 → 列号
	idx := map[string]int{}
	for i, h := range records[0] {
		h = strings.TrimSpace(strings.ToLower(strings.TrimPrefix(h, "\ufeff")))
		for key, aliases := range colAliases {
			for _, a := range aliases {
				if h == a {
					if _, dup := idx[key]; !dup {
						idx[key] = i
					}
				}
			}
		}
	}
	get := func(rec []string, key string) string {
		if i, ok := idx[key]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	var out []row
	for lineNo, rec := range records[1:] {
		r := row{
			Username: get(rec, "username"),
			Email:    strings.ToLower(get(rec, "email")),
			Phone:    get(rec, "phone"),
			Company:  get(rec, "company"),
			Balance:  get(rec, "balance"),
		}
		r.DisplayName = get(rec, "name")
		if r.DisplayName == "" {
			r.DisplayName = strings.TrimSpace(get(rec, "firstname") + " " + get(rec, "lastname"))
		}
		// WHMCS 登录名就是邮箱；其余格式 username 缺省也回退邮箱
		if r.Username == "" && (format == "whmcs" || r.Email != "") {
			r.Username = r.Email
		}
		if r.Username == "" {
			fmt.Printf("  第 %d 行缺少 username/email，跳过\n", lineNo+2)
			continue
		}
		if r.Balance != "" {
			if _, err := money.ParseStrict(r.Balance); err != nil {
				fmt.Printf("  第 %d 行余额 %q 非法，按 0 处理\n", lineNo+2, r.Balance)
				r.Balance = ""
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// importOne 导入单条（user + tenant + cash 账户 + 余额调账）。
func importOne(ctx context.Context, db *pgxpool.Pool, r row, operator int64) string {
	// 幂等：username 已存在直接跳过
	var exists int
	if err := db.QueryRow(ctx,
		`SELECT COUNT(*) FROM users WHERE username = $1`, r.Username).Scan(&exists); err != nil {
		log.Printf("  %s: 查重失败: %v", r.Username, err)
		return "failed"
	}
	if exists > 0 {
		return "skipped"
	}

	// 随机密码（不可登录，等待重置）
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	hashed, err := password.HashPassword("Imp!" + hex.EncodeToString(buf))
	if err != nil {
		log.Printf("  %s: 生成密码失败: %v", r.Username, err)
		return "failed"
	}

	var userID int64
	if err := db.QueryRow(ctx, `
		INSERT INTO users (username, nickname, password, email, phone, status, permission)
		VALUES ($1, $2, $3, NULLIF($4,''), NULLIF($5,''), 1, 2) RETURNING id`,
		r.Username, orDefault(r.DisplayName, r.Username), hashed, r.Email, r.Phone).Scan(&userID); err != nil {
		log.Printf("  %s: 建用户失败: %v", r.Username, err)
		return "failed"
	}

	tenantName := orDefault(r.Company, orDefault(r.DisplayName, r.Username))
	tenantType := 1 // 个人
	if r.Company != "" {
		tenantType = 2 // 企业
	}
	var tenantID int64
	if err := db.QueryRow(ctx, `
		INSERT INTO tenants (user_id, name, type, status, real_name_status,
		    contact_email, contact_phone, credit_limit, balance_alert_threshold)
		VALUES ($1, $2, $3, 1, 0, NULLIF($4,''), NULLIF($5,''), 0, 0) RETURNING id`,
		userID, tenantName, tenantType, r.Email, r.Phone).Scan(&tenantID); err != nil {
		log.Printf("  %s: 建租户失败: %v", r.Username, err)
		return "failed"
	}

	var accountID int64
	if err := db.QueryRow(ctx, `
		INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		    total_recharged, total_consumed, credit_limit, priority, status)
		VALUES ($1, 'cash', 'CNY', '现金账户', 0, 0, 0, 0, 0, 0, 1) RETURNING id`,
		tenantID).Scan(&accountID); err != nil {
		log.Printf("  %s: 建资产账户失败: %v", r.Username, err)
		return "failed"
	}

	// 余额走管理端调账同一 repo 路径（AT+TR 双账，三表对账不破）
	if bal := money.Normalize(r.Balance); r.Balance != "" && money.Parse(bal).IsPositive() {
		reason := "存量客户导入余额"
		if ok := repo.NewAssetRepo().AdminAdjustAssetAccount(ctx, &repo.AdjustAggregateReq{
			AccountId:  accountID,
			Amount:     bal,
			OperatorID: operator,
			Reason:     reason,
		}); !ok {
			log.Printf("  %s: 余额入账失败（用户/租户/账户已建，可后台手工调账 %s 元）", r.Username, bal)
			return "failed"
		}
	}
	fmt.Printf("  + %s (tenant=%d, balance=%s)\n", r.Username, tenantID, orDefault(r.Balance, "0"))
	return "imported"
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
