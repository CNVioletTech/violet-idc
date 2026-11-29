package demo_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/demo"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
)

// ListDemo 裸拷贝，没有任何补齐：DemoType 与 Extra 都会恒为零值
func ListDemo(result *repo.DemoFindListResp) *demo.ListDemoResp {
	var resp demo.ListDemoResp
	resp.List = utils.ArrCopyPtr[demo.DemoInfo](result.List)
	resp.Count = result.Count
	return &resp
}

// ListDemoFilled 调用同包 helper 补了 DemoType，只剩 Extra 该报
func ListDemoFilled(result *repo.DemoFindListResp) *demo.ListDemoResp {
	var resp demo.ListDemoResp
	resp.List = utils.ArrCopyPtr[demo.DemoInfo](result.List)
	fillDemoTypes(resp.List, result.List)
	resp.Count = result.Count
	return &resp
}

func fillDemoTypes(infos []*demo.DemoInfo, src []entity.Demo) {
	for i := range infos {
		if i < len(src) {
			infos[i].DemoType = int32(len(src[i].Type))
		}
	}
}

// ListDemoMapper 显式 mapper，一个字段都不该报
func ListDemoMapper(result *repo.DemoFindListResp) *demo.ListDemoResp {
	var resp demo.ListDemoResp
	for i := range result.List {
		resp.List = append(resp.List, toDemoInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return &resp
}

func toDemoInfo(d *entity.Demo) *demo.DemoInfo {
	return &demo.DemoInfo{
		Id:       d.Id,
		DemoType: int32(len(d.Type)),
		Name:     d.Name,
		Extra:    d.Note,
		Remark:   d.Note,
	}
}

// BuildRepoReq 请求方向的拷贝，响应方向的检查不该碰它
func BuildRepoReq(req *demo.ListDemoReq) *repo.DemoFindListReq {
	return utils.Copy[repo.DemoFindListReq](req)
}
