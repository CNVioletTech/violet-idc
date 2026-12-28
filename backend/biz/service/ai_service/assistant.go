// Package ai_service AI 客服助手：工单自动分类定级 + 基于知识库起草回复。
//
// 设计要点：
//   - 模型来源走插件（plugins/ai），后台可配多家并按优先级选用；
//   - 检索先用 Postgres 关键词打分（KB 标题/正文 + 历史已解决工单的人工答复），
//     把 Top-K 片段作为上下文喂给模型做 RAG；
//   - 任何失败都静默降级：不阻塞工单主流程，客服照常人工处理。
package ai_service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/llm"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// KBHit 一条检索命中的知识片段。
type KBHit struct {
	Source  string `json:"source"` // kb / ticket
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// Suggestion AI 给出的工单处理建议。
type Suggestion struct {
	Available   bool    `json:"available"`             // 是否有可用模型
	Provider    string  `json:"provider,omitempty"`    // 使用的模型厂商
	CategoryID  int64   `json:"category_id,omitempty"` // 建议分类
	Category    string  `json:"category,omitempty"`
	Priority    int     `json:"priority,omitempty"` // 建议优先级 1-4
	Reply       string  `json:"reply,omitempty"`    // 建议回复
	References  []KBHit `json:"references,omitempty"`
	TokensUsed  int     `json:"tokens_used,omitempty"`
	ElapsedMs   int64   `json:"elapsed_ms,omitempty"`
	Unavailable string  `json:"unavailable,omitempty"` // 不可用原因（供后台排查）
}

// keywords 从问题文本里粗提检索词。
// 不引分词库：中文按 2-gram 切片配合 ILIKE 已能覆盖大部分产品术语，
// 且避免为一个检索功能引入重量级依赖。
func keywords(text string, max int) []string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r > 127: // 中日韩等
			return r
		}
		return ' '
	}, text)

	seen := map[string]bool{}
	var out []string
	for _, tok := range strings.Fields(clean) {
		runes := []rune(tok)
		if len(runes) <= 8 && len(runes) >= 2 {
			if !seen[tok] {
				seen[tok] = true
				out = append(out, tok)
			}
		}
		// 中文长词再切 2-gram，提高召回
		if len(runes) > 3 {
			for i := 0; i+2 <= len(runes) && i < 12; i += 2 {
				g := string(runes[i : i+2])
				if !seen[g] {
					seen[g] = true
					out = append(out, g)
				}
			}
		}
		if len(out) >= max {
			break
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// SearchKnowledge 检索知识库与历史已解决工单，返回相关度最高的片段。
func SearchKnowledge(ctx context.Context, question string, limit int) []KBHit {
	hits := []KBHit{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return hits
	}
	kws := keywords(question, 12)
	if len(kws) == 0 {
		return hits
	}
	// 命中词数作为相关度打分
	pattern := make([]string, 0, len(kws))
	for _, k := range kws {
		pattern = append(pattern, "%"+k+"%")
	}

	rows, err := globals.DB.Pool.Query(ctx, `
		WITH kw AS (SELECT unnest($1::text[]) AS p)
		SELECT 'kb' AS source, a.id, a.title, LEFT(a.content, 900) AS content,
		       (SELECT COUNT(*) FROM kw WHERE a.title ILIKE kw.p) * 3
		     + (SELECT COUNT(*) FROM kw WHERE a.content ILIKE kw.p) AS score
		FROM kb_articles a
		WHERE a.status = 1 AND a.deleted_at IS NULL
		UNION ALL
		SELECT 'ticket', t.id, t.title,
		       LEFT(COALESCE((
		           SELECT r.content FROM ticket_replies r
		           WHERE r.ticket_id = t.id AND r.replier_type = 2
		           ORDER BY r.id DESC LIMIT 1), ''), 700),
		       (SELECT COUNT(*) FROM kw WHERE t.title ILIKE kw.p) * 3
		     + (SELECT COUNT(*) FROM kw WHERE t.content ILIKE kw.p) AS score
		FROM tickets t
		WHERE t.status = 4 AND t.deleted_at IS NULL AND `+repo.CustomerTicketSQL("t.related_type")+`
		  AND EXISTS (SELECT 1 FROM ticket_replies r WHERE r.ticket_id = t.id AND r.replier_type = 2)
		ORDER BY score DESC LIMIT $2`, pattern, limit)
	if err != nil {
		hlog.CtxWarnf(ctx, "ai: knowledge search failed: %v", err)
		return hits
	}
	defer rows.Close()
	for rows.Next() {
		var h KBHit
		var score int
		if rows.Scan(&h.Source, &h.ID, &h.Title, &h.Content, &score) == nil && score > 0 {
			hits = append(hits, h)
		}
	}
	return hits
}

// categories 取启用中的工单分类，供模型在既有分类里选择。
func categories(ctx context.Context) map[string]int64 {
	out := map[string]int64{}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT id, name FROM ticket_categories WHERE status = 1 ORDER BY sort_order, id LIMIT 30`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if rows.Scan(&id, &name) == nil {
			out[name] = id
		}
	}
	return out
}

// Suggest 为一个工单生成分类、优先级与建议回复。
// 无可用模型或调用失败时返回 Available=false，调用方应静默忽略。
func Suggest(ctx context.Context, title, content string) *Suggestion {
	s := &Suggestion{}
	client, provider := activeClient(ctx)
	if client == nil {
		s.Unavailable = "未启用任何 AI 模型或未配置 API Key"
		if aiSuspended() {
			// AI 是收费插件：开着但授权不可用时说清原因，别让人以为是 Key 配错了
			s.Unavailable = "AI 插件的授权不可用，已停用（授权恢复后自动恢复，见「系统管理 → 系统授权」）"
		}
		return s
	}
	s.Provider = provider

	question := title + "\n" + content
	refs := SearchKnowledge(ctx, question, 5)
	s.References = refs

	cats := categories(ctx)
	catNames := make([]string, 0, len(cats))
	for n := range cats {
		catNames = append(catNames, n)
	}

	var kb strings.Builder
	for i, h := range refs {
		fmt.Fprintf(&kb, "【参考%d·%s】%s\n%s\n\n", i+1,
			map[string]string{"kb": "知识库", "ticket": "历史工单"}[h.Source], h.Title, h.Content)
	}
	if kb.Len() == 0 {
		kb.WriteString("（暂无相关知识库内容）")
	}

	sys := "你是云计算/IDC 服务商的资深客服。请根据参考资料回答客户工单。" +
		"要求：1) 用简体中文；2) 语气专业友好；3) 只依据参考资料与通用常识作答，" +
		"资料不足时明确说明需要客户补充哪些信息，不要编造服务器配置、价格或政策；" +
		"4) 回复控制在 300 字内，可用短句分点。"

	catLine := "无预设分类"
	if len(catNames) > 0 {
		catLine = strings.Join(catNames, "、")
	}
	user := fmt.Sprintf(`客户工单：
标题：%s
内容：%s

参考资料：
%s
可选工单分类：%s

请严格按以下格式输出，不要输出其它内容：
CATEGORY: <从可选分类中选一个最贴切的；没有合适的写"其他">
PRIORITY: <1=低 2=中 3=高 4=紧急，只写数字>
REPLY:
<给客户的回复正文>`, title, content, kb.String(), catLine)

	start := time.Now()
	resp, err := client.Chat(ctx, llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: sys},
			{Role: "user", Content: user},
		},
		Temperature: 0.3,
		MaxTokens:   800,
	})
	s.ElapsedMs = time.Since(start).Milliseconds()
	if err != nil {
		hlog.CtxWarnf(ctx, "ai: suggest failed (provider=%s): %v", provider, err)
		s.Unavailable = err.Error()
		return s
	}
	s.TokensUsed = resp.PromptTokens + resp.OutputTokens

	cat, pri, reply := parseSuggestion(resp.Content)
	s.Category = cat
	if id, ok := cats[cat]; ok {
		s.CategoryID = id
	}
	s.Priority = pri
	s.Reply = reply
	s.Available = reply != ""
	if !s.Available {
		s.Unavailable = "模型返回内容为空"
	}
	return s
}

// parseSuggestion 解析模型的结构化输出。
// 模型偶尔会漏字段或加多余修饰，这里按行宽松解析而不是要求严格 JSON，
// 以免一个格式偏差就让整条建议作废。
func parseSuggestion(text string) (category string, priority int, reply string) {
	priority = 2
	lines := strings.Split(text, "\n")
	var replyLines []string
	inReply := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		switch {
		case !inReply && strings.HasPrefix(upper, "CATEGORY:"):
			category = strings.TrimSpace(trimmed[len("CATEGORY:"):])
		case !inReply && strings.HasPrefix(upper, "PRIORITY:"):
			v := strings.TrimSpace(trimmed[len("PRIORITY:"):])
			for _, r := range v {
				if r >= '1' && r <= '4' {
					priority = int(r - '0')
					break
				}
			}
		case !inReply && strings.HasPrefix(upper, "REPLY:"):
			inReply = true
			if rest := strings.TrimSpace(trimmed[len("REPLY:"):]); rest != "" {
				replyLines = append(replyLines, rest)
			}
		case inReply:
			replyLines = append(replyLines, line)
		}
	}
	reply = strings.TrimSpace(strings.Join(replyLines, "\n"))
	// 模型没按格式走时，把全文当作回复兜底
	if reply == "" && strings.TrimSpace(text) != "" && category == "" {
		reply = strings.TrimSpace(text)
	}
	return category, priority, reply
}

// aiSuspended 有没有开着、但因为授权不可用而停用的 AI 插件（AI 插件名都以 ai_ 开头）。
func aiSuspended() bool {
	if globals.PluginManager == nil {
		return false
	}
	for _, p := range globals.PluginManager.SuspendedPlugins() {
		if strings.HasPrefix(p.Name, "ai_") {
			return true
		}
	}
	return false
}
