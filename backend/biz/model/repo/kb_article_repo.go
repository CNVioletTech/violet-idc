// KbArticle 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import "strings"

// KbArticleRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type KbArticleRepo interface {
	KbArticleRepoBase // 嵌入 kb_article_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*KbArticleWithRelations, error)
}

// NewKbArticleRepo 返回默认的仓储实现
// 实现来自 kb_article_repo.gen.go
func NewKbArticleRepo() KbArticleRepo {
	return &KbArticleRepoImpl{}
}

// 验证 KbArticleRepoImpl 实现了 KbArticleRepo 接口
var _ KbArticleRepo = (*KbArticleRepoImpl)(nil)

// ============ 自定义方法实现 ============

// 在此处添加自定义方法的实现
// 示例:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type KbArticleWithRelations struct {
//     KbArticle entity.KbArticle
//     Relations []Related
// }
//
// func (r *KbArticleRepoImpl) FindWithRelations(ctx context.Context, id int64) (*KbArticleWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

// escapeKbLike 转义 LIKE/ILIKE 模式里的通配符。
//
// FindList 把关键词直接包在 %...% 里做 ILIKE。用户搜 "100%" 或 "a_b"，
// % 和 _ 会被当成通配符：前者退化成"匹配所有以 100 开头的"，后者把下划线
// 当成任意单字符。真正难受的是拿它当搜索框用时，一个 "%" 就是全表扫描 +
// 全表返回。反斜杠必须先转，否则后面补的转义符会被它吃掉。
//
// 配套的 ILIKE 表达式必须带 ESCAPE '\'（pg 的默认转义符就是反斜杠，
// 但显式写出来不受 standard_conforming_strings 设置影响）。
//
// ⚠️ 调用点在 kb_article_repo.gen.go（生成文件）里。重新生成代码后需要
// 把这三处 ILIKE 的转义补回去，或者改生成器模板。
func escapeKbLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)
	return r.Replace(s)
}
