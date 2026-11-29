package oauth_app_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/oauth_app"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *OAuthAppService) ListOAuthApps(ctx context.Context, c *app.RequestContext, req *oauth_app.ListOAuthAppsReq) (*oauth_app.ListOAuthAppsResp, int) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return nil, code.Unauthorized
	}

	result := s.oauthAppRepo.FindList(ctx, &repo.OauthAppFindListReq{
		Page:   req.Page,
		Limit:  req.Limit,
		UserId: &userID,
	})

	list := make([]*oauth_app.OAuthAppDetail, 0, len(result.List))
	for i := range result.List {
		list = append(list, entityToDetail(&result.List[i]))
	}

	return &oauth_app.ListOAuthAppsResp{
		List:  list,
		Count: result.Count,
	}, code.Success
}
