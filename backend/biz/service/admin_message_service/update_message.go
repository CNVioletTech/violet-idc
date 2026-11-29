package admin_message_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/admin_message"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// UpdateMessage 更新站内信。
//
// 只写白名单字段，不再用 utils.CopyInto 整体覆盖。CopyInto 会把请求里出现的
// **任何**同名字段刷进实体，于是这个接口顺带成了以下几件事的入口：
//   - 改 admin_id / target_id：把一条消息移交给别的管理员或改投给别的用户，
//     而 creator_id 记录的还是原作者——留痕和事实对不上
//   - 改 read_at：阅读回执是"用户确实看过"的事实记录，不该由写接口伪造
//   - 改 metadata：一段自由 JSON，管理端没有编辑入口，开着只是多一个可写面
//
// 上面这几个字段有各自的正当变更路径（发消息时指定、用户读消息时回写），
// 不该挤在这个"编辑内容"的接口里。要加字段请显式加进下面这段，
// 别改回整体拷贝。
func (s *AdminMessageService) UpdateMessage(ctx context.Context, c *app.RequestContext, req *admin_message.UpdateMessageReq) (*admin_message.CommonResp, int) {
	var resp admin_message.CommonResp

	existing := s.messageRepo.FindByID(ctx, req.Id)
	if existing == nil {
		return nil, code.RecordNotFound
	}

	// ---- 白名单：只有这些字段可以被这个接口改 ----
	if req.Type != nil {
		existing.Type = *req.Type
	}
	if req.Status != nil {
		existing.Status = int16(*req.Status)
	}
	if req.Title != nil {
		existing.Title = *req.Title
	}
	if req.Content != nil {
		existing.Content = zeronull.Text(*req.Content)
	}
	if req.Description != nil {
		existing.Description = zeronull.Text(*req.Description)
	}
	if req.Remark != nil {
		existing.Remark = zeronull.Text(*req.Remark)
	}

	ok := s.messageRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}

	return &resp, code.Success
}
