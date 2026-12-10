// enumgen 从后端权威来源生成前端枚举常量，取代前端手写的 Record<number,...> 字典。
//
// 为什么不直接解析 proto 注释：
//   - idl/hertz/*.proto（API proto）的注释已被证实多处写错（见 registry 里的
//     ProtoKnownWrong 标注），其生成物 biz/model/hertz/**/*.pb.go 里的注释同样错。
//   - 同一个概念枚举在“存储层”和“API 层”表示不同（如 coupon.type 存字符串
//     discount_amount，API 返回 int 1；billing_type 在 pricing_plans 存 varchar，
//     在 service_instances 经 mapper 转成 int 出参）。纯解析某一层都会产出错误方向。
//
// 因此权威值直接内联在下方 registry 里，每条都标注真实来源（哪个 Go const /
// mapper 函数 / 库列），并对能对上的 API proto 注释做“漂移校验”：
//   - proto 注释与 registry 一致：静默通过。
//   - proto 注释与 registry 不一致且已知 proto 是错的（ProtoKnownWrong=true）：
//     打印一条“已知错误已被覆盖”提示，正常退出。
//   - proto 注释与 registry 不一致且未登记为已知错误：这是“新漂移”，退出码 1，
//     逼迫改动者要么修 proto、要么把新事实登记进 registry。这就是这套机制要挡住
//     的“下一次同类方向反转”。
//
// 权威优先级（冲突时从高到低）：
//  1. biz/service 层 Go const 与 mapper 函数（接口实际 int 取值与判定行为）
//  2. DB 列注释 + 实测数据（存储层地面真相，用于代码没有显式 const 的档位）
//  3. idl/entity/*.proto 的 orm.comment（参考，个别已错）
//  4. idl/hertz/*.proto（API proto）注释及其 *.pb.go 生成物（最低，已证实多处错）
//
// 跑法：go run ./tools/enumgen         生成/更新前端产物
//
//	go run ./tools/enumgen -check  只校验不写文件（proto 有新漂移时非零退出）
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// entry 是一个枚举档位。
type entry struct {
	Value int    // 数值键（API 层实际取值）
	Label string // 中文文案
	Tag   string // Element Plus tag type：success/warning/danger/info；为空表示纯文案枚举
}

// enumDef 定义一个枚举及其权威来源与 proto 漂移校验信息。
type enumDef struct {
	TSName  string  // 生成的 TS 常量名
	Doc     string  // 生成到 TS 的说明
	Entries []entry // 权威档位

	// Source 记录权威来源（层 1/2），写进产物注释，出问题时可回溯。
	Source string

	// 以下用于对 API proto 注释做漂移校验。ProtoFile 为空表示不校验。
	ProtoFile    string         // 相对仓库根的 API proto 路径
	ProtoComment string         // 该枚举在 proto 里的一段注释原文（用于定位那一行）
	ProtoParsed  map[int]string // 从上面注释解析出的“proto 声称的” value→label
	// ProtoKnownWrong=true 表示我们**已知** proto 注释是错的，registry 才是对的。
	// 校验发现不一致时只提示、不失败。
	ProtoKnownWrong bool
	// WrongNote 说明 proto 到底错在哪，打印出来并写进产物。
	WrongNote string
}

// registry 是全部权威枚举。本轮只落地 5 个本轮出过方向反转的枚举，
// 其余在 tools/enumgen/README.md 里列为“待迁移”。
var registry = []enumDef{
	{
		TSName: "TENANT_TYPE",
		Doc:    "租户类型",
		Source: "库 tenants.type 实测(个人=1) + tenant_service/mapper.go fillTenantInfo；" +
			"entity/tenant.proto 与库列注释均为“1个人 2企业”",
		Entries: []entry{
			{1, "个人", ""},
			{2, "企业", ""},
		},
		ProtoFile:    "idl/hertz/tenant/tenant.proto",
		ProtoComment: "租户类型: 1个人 2企业",
		ProtoParsed:  map[int]string{1: "个人", 2: "企业"},
	},
	{
		TSName: "REAL_NAME_STATUS",
		Doc:    "租户实名状态（叫法统一为「已实名 / 未实名」，2.6.0.0）",
		Source: "biz/service/tenant_service/submit_real_name.go 常量 " +
			"realNameStatusVerified=1 / realNameStatusReview=2；entity/tenant.proto 注释同此",
		Entries: []entry{
			{0, "未实名", "info"},
			{1, "已实名", "success"},
			{2, "审核中", "warning"},
			{3, "认证失败", "danger"},
		},
		ProtoFile:    "idl/hertz/tenant/tenant.proto",
		ProtoComment: "实名认证状态: 0未认证 1审核中 2已认证 3认证失败",
		// proto 把 1/2 写反：声称 1=审核中 2=已认证
		ProtoParsed:     map[int]string{0: "未认证", 1: "审核中", 2: "已认证", 3: "认证失败"},
		ProtoKnownWrong: true,
		WrongNote: "idl/hertz/tenant/tenant.proto 及生成物 tenant.pb.go 把 real_name_status 的 " +
			"1/2 写反（写成“1审核中 2已认证”）。以 submit_real_name.go 常量为准：1=已实名 2=审核中。",
	},
	{
		TSName: "REAL_NAME_VERIFY_STATUS",
		Doc:    "实名核验流水状态（real_name_verifications.status）",
		Source: "biz/model/entity/real_name_verification.go 常量 " +
			"RealNameVerifyStatusPending=1 / Passed=2 / Rejected=3；库列注释同此",
		Entries: []entry{
			{1, "进行中", "warning"},
			{2, "通过", "success"},
			{3, "未通过", "danger"},
		},
		// 该表没有对应的 API proto（手写实体 + 手写路由），无漂移可校验
	},
	{
		TSName: "REAL_NAME_VERIFY_SOURCE",
		Doc:    "实名核验发起方式（real_name_verifications.source）",
		Source: "biz/model/entity/real_name_verification.go 常量 " +
			"RealNameVerifySourcePlugin=1 / RealNameVerifySourceManual=2",
		Entries: []entry{
			{1, "在线核验", ""},
			{2, "人工审批", ""},
		},
	},
	{
		TSName: "BILLING_TYPE",
		Doc:    "服务实例计费类型（API 层数值）",
		Source: "biz/service/service_instance_service/mapper.go billingTypeStrToInt：" +
			"prepaid→1 postpaid→2 one_time→3（库 service_instances.billing_type 存字符串，API 转成 int 出参）",
		Entries: []entry{
			{1, "包周期", ""},
			{2, "按量", ""},
			{3, "一次性", ""},
		},
		ProtoFile:    "idl/hertz/service_instance/service_instance.proto",
		ProtoComment: "计费类型: 1包周期 2按量 3一次性",
		ProtoParsed:  map[int]string{1: "包周期", 2: "按量", 3: "一次性"},
	},
	{
		TSName: "BILLING_CYCLE",
		Doc:    "计费周期（API 层数值，服务实例/续费/下单链路）",
		Source: "biz/service/pricing_service/billing_cycle.go cycleNames：" +
			"monthly→1 quarterly→2 semi_annually→3 annually→4 hourly→5",
		Entries: []entry{
			{1, "月付", ""},
			{2, "季付", ""},
			{3, "半年付", ""},
			{4, "年付", ""},
			// 5 是 hourly，不是"两年"：cycleNames/knownCycles 都收了它，
			// 漏掉的话按小时计费的实例在前端一律显示 '-'
			{5, "按小时", ""},
		},
		ProtoFile:    "idl/hertz/service_instance/service_instance.proto",
		ProtoComment: "计费周期: 1月 2季 3半年 4年",
		ProtoParsed:  map[int]string{1: "月", 2: "季", 3: "半年", 4: "年"}, // 文案口径不同(月 vs 月付)，见下方 labelOnlyDrift
	},
	{
		TSName: "COUPON_TYPE",
		Doc:    "优惠券类型（API 层数值）",
		Source: "biz/service/coupon_service：couponTypeName / couponTypeToInt：" +
			"1↔discount_amount 2↔discount_rate 3↔credit 4↔free_trial（库 coupons/coupon_templates.type 存字符串）",
		Entries: []entry{
			{1, "满减", ""},
			{2, "折扣", ""},
			{3, "固定金额", ""},
			{4, "免费试用", ""},
		},
		ProtoFile:    "idl/hertz/coupon/coupon.proto",
		ProtoComment: "优惠券类型: 1满减 2折扣 3固定金额 4免费试用",
		ProtoParsed:  map[int]string{1: "满减", 2: "折扣", 3: "固定金额", 4: "免费试用"},
	},
}

// couponEntityCode 是 coupon_type 数值 ↔ 库 entity.type 字符串的权威映射，
// 来源 biz/service/coupon_service/admin_create_coupon_template.go couponTypeName。
// 前端 admin-catalog.ts 的 CT_STR/CT_INT 收敛引用它，避免第 22 处手抄。
var couponEntityCode = []struct {
	Value int
	Code  string
}{
	{1, "discount_amount"},
	{2, "discount_rate"},
	{3, "credit"},
	{4, "free_trial"},
}

const outputRel = "../eleadmin/src/api/smart/enums.generated.ts"

func main() {
	check := flag.Bool("check", false, "只校验 proto 漂移，不写文件；有新漂移时非零退出")
	flag.Parse()

	repoRoot, err := findRepoRoot()
	if err != nil {
		fatal(err)
	}

	// 漂移校验：这是护栏的核心，比生成本身更重要。
	newDrift := false
	for _, d := range registry {
		if d.ProtoFile == "" {
			continue
		}
		protoOK := verifyProtoPresent(filepath.Join(repoRoot, d.ProtoFile), d.ProtoComment)
		if !protoOK {
			// proto 里的注释原文变了 —— 可能有人改了 proto。必须人来确认方向。
			fmt.Fprintf(os.Stderr, "[漂移] %s：在 %s 找不到登记的注释原文 %q，请确认 proto 是否改动，并同步 registry。\n",
				d.TSName, d.ProtoFile, d.ProtoComment)
			newDrift = true
			continue
		}
		// 值层面：proto 声称的 value→label 与 registry 是否一致（忽略“月/月付”这类后缀差异）。
		if diff := valueDrift(d); diff != "" {
			if d.ProtoKnownWrong {
				fmt.Fprintf(os.Stderr, "[已知错误·已覆盖] %s：%s\n", d.TSName, d.WrongNote)
			} else {
				fmt.Fprintf(os.Stderr, "[漂移] %s：proto 注释与权威 registry 不一致且未登记为已知错误：%s\n", d.TSName, diff)
				newDrift = true
			}
		}
	}

	if *check {
		if newDrift {
			os.Exit(1)
		}
		fmt.Println("enumgen -check：无新漂移。")
		return
	}
	if newDrift {
		// 生成模式下遇到未登记的新漂移也应失败，避免把错误方向固化进产物。
		fatal(fmt.Errorf("检测到未登记的 proto 漂移，已中止生成；请先处理上面的 [漂移] 提示"))
	}

	out := render()
	outPath := filepath.Clean(filepath.Join(repoRoot, outputRel))
	if err := os.WriteFile(outPath, []byte(out), 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("已生成 %s（%d 个枚举）\n", outPath, len(registry))
}

// render 产出稳定的 TS 文本（键排序，跑两次 diff 为空）。
func render() string {
	var b strings.Builder
	b.WriteString("// 本文件由 backend/tools/enumgen 生成，请勿手改。\n")
	b.WriteString("// 生成命令：go run ./tools/enumgen（在后端仓库根目录）。\n")
	b.WriteString("// 权威来源：后端 biz/service 层 const/mapper > 库列 > proto 注释（proto 已知多处错，见各枚举注释）。\n")
	b.WriteString("//\n")
	b.WriteString("// 前端手写的 Record<number,...> 字典应改为引用本文件，避免“各自抄一遍 proto 注释”导致方向反转。\n\n")

	b.WriteString("export interface EnumTag {\n  text: string;\n  type: string;\n}\n\n")

	for _, d := range registry {
		// 说明块
		b.WriteString(fmt.Sprintf("/**\n * %s\n", d.Doc))
		b.WriteString(fmt.Sprintf(" * 权威来源：%s\n", d.Source))
		if d.ProtoKnownWrong {
			b.WriteString(fmt.Sprintf(" * 注意：%s\n", d.WrongNote))
		}
		b.WriteString(" */\n")

		hasTag := false
		for _, e := range d.Entries {
			if e.Tag != "" {
				hasTag = true
			}
		}
		entries := append([]entry(nil), d.Entries...)
		sort.Slice(entries, func(i, j int) bool { return entries[i].Value < entries[j].Value })

		if hasTag {
			b.WriteString(fmt.Sprintf("export const %s: Record<number, EnumTag> = {\n", d.TSName))
			for _, e := range entries {
				b.WriteString(fmt.Sprintf("  %d: { text: %q, type: %q },\n", e.Value, e.Label, e.Tag))
			}
			b.WriteString("};\n")
			// 便捷取文案 / 取 tag 颜色
			fn := lowerFirst(camel(d.TSName))
			b.WriteString(fmt.Sprintf("export const %sText = (v?: number | null): string =>\n  %s[Number(v)]?.text ?? '-';\n",
				fn, d.TSName))
			b.WriteString(fmt.Sprintf("export const %sTag = (v?: number | null): string =>\n  %s[Number(v)]?.type ?? 'info';\n\n",
				fn, d.TSName))
		} else {
			b.WriteString(fmt.Sprintf("export const %s: Record<number, string> = {\n", d.TSName))
			for _, e := range entries {
				b.WriteString(fmt.Sprintf("  %d: %q,\n", e.Value, e.Label))
			}
			b.WriteString("};\n")
			b.WriteString(fmt.Sprintf("export const %sText = (v?: number | null): string =>\n  %s[Number(v)] ?? '-';\n\n",
				lowerFirst(camel(d.TSName)), d.TSName))
		}
	}

	// coupon_type 数值 ↔ 库字符串编码，供 catalog 的编解码收敛引用。
	b.WriteString("/**\n * 优惠券类型：API 数值 ↔ 库 entity.type 字符串编码。\n")
	b.WriteString(" * 来源 biz/service/coupon_service/admin_create_coupon_template.go couponTypeName。\n */\n")
	b.WriteString("export const COUPON_TYPE_CODE: Record<number, string> = {\n")
	for _, c := range couponEntityCode {
		b.WriteString(fmt.Sprintf("  %d: %q,\n", c.Value, c.Code))
	}
	b.WriteString("};\n")
	b.WriteString("export const COUPON_TYPE_CODE_INV: Record<string, number> = {\n")
	for _, c := range couponEntityCode {
		b.WriteString(fmt.Sprintf("  %s: %d,\n", c.Code, c.Value))
	}
	b.WriteString("};\n")

	return b.String()
}

// verifyProtoPresent 确认 proto 文件里仍含有登记的注释原文（用于侦测 proto 被改动）。
func verifyProtoPresent(path, comment string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		if strings.Contains(sc.Text(), comment) {
			return true
		}
	}
	return false
}

// valueDrift 比较 proto 声称的 value→label 与 registry。仅比较**数值到键的映射方向**，
// 文案后缀差异（“月”vs“月付”）不算漂移。返回非空表示存在方向级别的不一致。
func valueDrift(d enumDef) string {
	if d.ProtoParsed == nil {
		return ""
	}
	reg := map[int]string{}
	for _, e := range d.Entries {
		reg[e.Value] = e.Label
	}
	var diffs []string
	keys := make([]int, 0, len(d.ProtoParsed))
	for k := range d.ProtoParsed {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		pl := strings.TrimSpace(d.ProtoParsed[k])
		rl, ok := reg[k]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("proto 有 %d=%s 但 registry 无此档", k, pl))
			continue
		}
		// 方向判定：任一方是另一方的前缀即视为同义（月/月付、季/季付）。
		if !labelCompatible(pl, rl) {
			diffs = append(diffs, fmt.Sprintf("%d：proto=%q registry=%q", k, pl, rl))
		}
	}
	return strings.Join(diffs, "；")
}

func labelCompatible(a, b string) bool {
	return a == b || strings.HasPrefix(b, a) || strings.HasPrefix(a, b)
}

func findRepoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := wd; ; {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("未找到 go.mod（仓库根）")
		}
		dir = parent
	}
}

func camel(s string) string {
	parts := strings.Split(strings.ToLower(s), "_")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "enumgen 失败:", err)
	os.Exit(1)
}
