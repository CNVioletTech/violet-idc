package oauth_server_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/oauth_server"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthServerService) GetUserInfo(ctx context.Context, c *app.RequestContext, req *oauth_server.OAuthUserInfoReq) (*oauth_server.OAuthUserInfoResp, int) {
	userID, ok := middleware.GetOAuthUserIDFromContext(c)
	if !ok {
		return nil, code.Unauthorized
	}

	user := s.userRepo.FindByID(ctx, userID)
	if user == nil {
		return nil, code.Unauthorized
	}

	return &oauth_server.OAuthUserInfoResp{
		Id:       user.Id,
		Username: user.Username,
		Nickname: string(user.Nickname),
		Avatar:   string(user.Avatar),
	}, code.Success
}
