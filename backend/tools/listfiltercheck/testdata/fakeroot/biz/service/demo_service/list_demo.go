// 测试夹具：模拟三种典型的服务层写法。位于 testdata 下，不参与编译。
package demo_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/demo"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
)

// ListDemo 泛型拷贝：Keyword 在仓储里没有同名字段，会被静默丢弃
func (s *DemoService) ListDemo(ctx context.Context, req *demo.ListDemoReq) {
	repoReq := utils.Copy[repo.DemoFindListReq](req)
	s.demoRepo.FindList(ctx, repoReq)
}

// ManualListDemo 手工构造：DemoType 两边都有字段，但这里忘了赋值
func (s *DemoService) ManualListDemo(ctx context.Context, req *demo.ManualListDemoReq) {
	repoReq := &repo.ManualDemoFindListReq{
		Page:   req.Page,
		Limit:  req.Limit,
		Status: req.Status,
		Alias:  req.RenamedOne,
	}
	s.demoRepo.FindList(ctx, repoReq)
}

// OkListDemo 名字对不上但显式补齐了，属于正确写法
func (s *DemoService) OkListDemo(ctx context.Context, req *demo.OkListDemoReq) {
	repoReq := utils.Copy[repo.OkDemoFindListReq](req)
	repoReq.OwnerId = req.UserId
	s.demoRepo.FindList(ctx, repoReq)
}

// SplitListDemo 把 req 转交给同包的辅助函数：检查器应当追进去，
// 只有辅助函数里也没人读的字段才算丢失
func (s *DemoService) SplitListDemo(ctx context.Context, req *demo.SplitListDemoReq) {
	repoReq := &repo.SplitDemoFindListReq{Page: req.Page, Limit: req.Limit}
	applySplitFilters(repoReq, req)
	s.demoRepo.FindList(ctx, repoReq)
}

func applySplitFilters(out *repo.SplitDemoFindListReq, req *demo.SplitListDemoReq) {
	out.Status = req.Status
	out.Name = req.Name
}
