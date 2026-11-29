// Package search_service 顶栏全局搜索。
//
// 搜索源可注册：每一类结果（实例、订单、账单、工单、帮助文档……）是一个 Source，
// 各自查各自的表、各自带 LIMIT。域名等后来的模块在自己的注册文件里调
// RegisterUserSource / RegisterAdminSource 接进来，不用改这里：
//
//	search_service.RegisterUserSource(search_service.UserSource{
//		Type: "domain", Label: "域名", Order: 25,
//		Search: func(ctx context.Context, q search_service.UserQuery) ([]search_service.Hit, error) { ... },
//	})
//
// 性能口径：
//   - 客户端每类查询都先按 tenant_id（有索引）收窄，再在本客户的数据里匹配，量级是几十到几千行；
//   - 管理端先走唯一索引精确匹配（用户名 / 邮箱 / 手机 / 单号），不够条数再模糊匹配补齐；
//   - 每类 LIMIT（默认 5，最多 10），各类并发查，每类单独 2 秒超时，超时的那类不返回、不拖累别的；
//   - ILIKE 的 % _ \ 一律转义（LikePattern），关键词里的通配符不会变成全表扫描的放大器。
package search_service

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	defaultLimit  = 5
	maxLimit      = 10
	maxKeywordLen = 64
	sourceTimeout = 2 * time.Second
)

// Hit 一条搜索结果。Extra 里放前端跳转要用的 ID（各类型的键见接口文档）。
type Hit struct {
	Type     string         `json:"type"`
	Id       int64          `json:"id"`
	Title    string         `json:"title"`
	Subtitle string         `json:"subtitle"`
	Extra    map[string]any `json:"extra,omitempty"`
}

// Group 一类结果。
type Group struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	Items []Hit  `json:"items"`
}

// UserQuery 客户端一次搜索。
type UserQuery struct {
	TenantID        int64
	UserID          int64
	SeesWholeTenant bool   // 所有者 / 管理员子账号；受限子账号只搜得到自己提的工单
	Keyword         string // 原始关键词（已去首尾空白）
	Like            string // 已转义的 %关键词%，配合 ESCAPE '\' 用
	Limit           int
}

// AdminQuery 管理端一次搜索。
type AdminQuery struct {
	AdminID int64
	Keyword string
	Like    string
	Limit   int
}

// UserSource 客户端搜索源。
type UserSource struct {
	Type   string
	Label  string
	Order  int
	Search func(ctx context.Context, q UserQuery) ([]Hit, error)
}

// AdminSource 管理端搜索源。Authority 是看这类结果需要的权限点（通常就是该类列表页的查看权限）。
type AdminSource struct {
	Type      string
	Label     string
	Order     int
	Authority string
	Search    func(ctx context.Context, q AdminQuery) ([]Hit, error)
}

var (
	mu           sync.RWMutex
	userSources  = map[string]UserSource{}
	adminSources = map[string]AdminSource{}
)

// RegisterUserSource 登记（或替换同 Type 的）客户端搜索源。
func RegisterUserSource(s UserSource) {
	if s.Type == "" || s.Search == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	userSources[s.Type] = s
}

// RegisterAdminSource 登记（或替换同 Type 的）管理端搜索源。
func RegisterAdminSource(s AdminSource) {
	if s.Type == "" || s.Search == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	adminSources[s.Type] = s
}

// TypeItem 一个可搜的类型（前端做"只搜某类"的筛选用）。
type TypeItem struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

// UserTypes 客户端可搜的类型（按 Order）。
func UserTypes() []TypeItem {
	mu.RLock()
	defer mu.RUnlock()
	list := make([]UserSource, 0, len(userSources))
	for _, s := range userSources {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Order < list[j].Order })
	out := make([]TypeItem, 0, len(list))
	for _, s := range list {
		out = append(out, TypeItem{Type: s.Type, Label: s.Label})
	}
	return out
}

// AdminTypes 管理端可搜的类型（已按权限过滤）。
func AdminTypes(can func(authority string) bool) []TypeItem {
	mu.RLock()
	defer mu.RUnlock()
	list := make([]AdminSource, 0, len(adminSources))
	for _, s := range adminSources {
		if s.Authority == "" || can == nil || can(s.Authority) {
			list = append(list, s)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Order < list[j].Order })
	out := make([]TypeItem, 0, len(list))
	for _, s := range list {
		out = append(out, TypeItem{Type: s.Type, Label: s.Label})
	}
	return out
}

// LikePattern 关键词 → %关键词%（转义 \ % _，配合 ESCAPE '\' 使用）。
func LikePattern(kw string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(kw) + "%"
}

// normalize 校验关键词与条数。
func normalize(kw string, limit int) (string, int, int) {
	kw = strings.TrimSpace(kw)
	if kw == "" {
		return "", 0, code.SearchKeywordRequired
	}
	if utf8.RuneCountInString(kw) > maxKeywordLen {
		return "", 0, code.SearchKeywordTooLong
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	return kw, limit, code.Success
}

func wanted(types []string) map[string]bool {
	if len(types) == 0 {
		return nil
	}
	m := map[string]bool{}
	for _, t := range types {
		if t = strings.TrimSpace(t); t != "" {
			m[t] = true
		}
	}
	return m
}

type job struct {
	typ, label string
	order      int
	run        func(ctx context.Context) ([]Hit, error)
}

// runAll 并发跑各个源，按 Order 汇总；没结果的类型不出现在返回里。
func runAll(ctx context.Context, jobs []job) []Group {
	type res struct {
		job
		hits []Hit
	}
	out := make([]res, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func(i int, j job) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					hlog.CtxErrorf(ctx, "search: source %s panic: %v", j.typ, r)
				}
			}()
			sctx, cancel := context.WithTimeout(ctx, sourceTimeout)
			defer cancel()
			hits, err := j.run(sctx)
			if err != nil {
				hlog.CtxWarnf(ctx, "search: source %s: %v", j.typ, err)
				return
			}
			out[i] = res{job: j, hits: hits}
		}(i, j)
	}
	wg.Wait()
	sort.SliceStable(out, func(a, b int) bool { return out[a].order < out[b].order })
	groups := []Group{}
	for _, r := range out {
		if len(r.hits) == 0 {
			continue
		}
		for k := range r.hits {
			r.hits[k].Type = r.typ
		}
		groups = append(groups, Group{Type: r.typ, Label: r.label, Items: r.hits})
	}
	return groups
}

// SearchUser 客户端搜索。types 为空 = 全部类型。
func SearchUser(ctx context.Context, q UserQuery, types []string) ([]Group, int) {
	if q.TenantID <= 0 || q.UserID <= 0 {
		return nil, code.SearchIdentityMissing
	}
	kw, limit, ret := normalize(q.Keyword, q.Limit)
	if ret != code.Success {
		return nil, ret
	}
	q.Keyword, q.Limit, q.Like = kw, limit, LikePattern(kw)
	want := wanted(types)
	mu.RLock()
	jobs := make([]job, 0, len(userSources))
	for _, s := range userSources {
		if want != nil && !want[s.Type] {
			continue
		}
		s := s
		jobs = append(jobs, job{typ: s.Type, label: s.Label, order: s.Order, run: func(ctx context.Context) ([]Hit, error) {
			return s.Search(ctx, q)
		}})
	}
	mu.RUnlock()
	return runAll(ctx, jobs), code.Success
}

// SearchAdmin 管理端搜索。can 判断当前管理员有没有某个权限点；没有的类型直接不查。
func SearchAdmin(ctx context.Context, q AdminQuery, can func(authority string) bool, types []string) ([]Group, int) {
	kw, limit, ret := normalize(q.Keyword, q.Limit)
	if ret != code.Success {
		return nil, ret
	}
	q.Keyword, q.Limit, q.Like = kw, limit, LikePattern(kw)
	want := wanted(types)
	mu.RLock()
	jobs := make([]job, 0, len(adminSources))
	for _, s := range adminSources {
		if want != nil && !want[s.Type] {
			continue
		}
		if s.Authority != "" && (can == nil || !can(s.Authority)) {
			continue
		}
		s := s
		jobs = append(jobs, job{typ: s.Type, label: s.Label, order: s.Order, run: func(ctx context.Context) ([]Hit, error) {
			return s.Search(ctx, q)
		}})
	}
	mu.RUnlock()
	return runAll(ctx, jobs), code.Success
}

// numericID 关键词是纯数字时当 ID 用（"12" 直接命中实例 #12）。
func numericID(kw string) int64 {
	n, err := strconv.ParseInt(strings.TrimPrefix(kw, "#"), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
