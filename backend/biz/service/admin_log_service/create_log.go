package admin_log_service

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_log"
	"Printf/backend_template/pkg/code"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *AdminLogService) CreateLog(ctx context.Context, c *app.RequestContext, req *admin_log.CreateLogReq) (*admin_log.CommonResp, int) {
	var resp admin_log.CommonResp

	ipStr := strings.TrimSpace(req.Ip)
	method := strings.TrimSpace(req.Method)
	route := strings.TrimSpace(req.Route)
	ip, err := netip.ParseAddr(ipStr)

	if err != nil || !ip.IsValid() {
		return nil, code.InvalidRequest
	}
	requestID := strings.TrimSpace(req.GetRequestId())
	if requestID == "" {
		requestID = fmt.Sprintf("req-%d", time.Now().UnixNano())
	}

	entityData := &entity.Log{
		RequestId: requestID,
		UserId:    zeronull.Int8(req.GetUserId()),
		AdminId:   zeronull.Int8(req.GetAdminId()),
		Ip:        ip,
		Method:    strings.ToUpper(method),
		Route:     route,
		Headers:   toJSONAny(req.GetHeaders()),
		Request:   toJSONAny(req.GetRequest()),
		Response:  toJSONAny(req.GetResponse()),
	}

	ok := s.logRepo.Create(ctx, entityData)
	if !ok {
		return nil, code.CreateFailed
	}

	return &resp, code.Success
}

func toJSONAny(raw string) types.ANY {
	if strings.TrimSpace(raw) == "" {
		return types.ANY(nil)
	}
	var v any
	if err := sonic.Unmarshal([]byte(raw), &v); err == nil {
		return types.ANY(v)
	}
	return types.ANY(map[string]any{"raw": raw})
}
