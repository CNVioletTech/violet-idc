package sitecms

// 官网内容的输入净化。
//
// 规则本体已经挪到 pkg/htmlsan，这里只留本包用的别名。搬家的理由：
// 往 site_articles / site_banners / site_solutions 里写数据的入口不止后台表单，
// 数据导入（biz/service/data_transfer_service）也能写这三张表 —— 而 service
// 层不该反向 import 一个 handler 包。规则留在这里的话，两边迟早各写一份，
// 于是"后台存不进去的东西，换成导入就进去了"。
//
// 为什么必须在**写入**这一侧净化、以及为什么用分词器而不是正则，
// 见 pkg/htmlsan 的包注释。

import "Printf/backend_template/pkg/htmlsan"

// maxArticleContentLen 新闻正文长度上限。
const maxArticleContentLen = htmlsan.MaxArticleContentLen

func safeLink(raw string) bool      { return htmlsan.SafeLink(raw) }
func safeAssetURL(raw string) bool  { return htmlsan.SafeAssetURL(raw) }
func sanitizeHTML(in string) string { return htmlsan.SanitizeHTML(in) }
