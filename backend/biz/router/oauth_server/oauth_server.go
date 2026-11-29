package oauth_server

import (
	oauth_server "Printf/backend_template/biz/handler/oauth_server"
	"github.com/cloudwego/hertz/pkg/app/server"
)

// Register register routes based on the IDL 'api.${HTTP Method}' annotation.
func Register(r *server.Hertz) {

	root := r.Group("/", rootMw()...)
	{
		_api := root.Group("/api", _apiMw()...)
		{
			_v1 := _api.Group("/v1", _v1Mw()...)
			{
				_oauth := _v1.Group("/oauth", _oauthMw()...)
				_oauth.GET("/authorize", append(_getauthorizeinfoMw(), oauth_server.GetAuthorizeInfo)...)
				_oauth.POST("/token", append(_exchangetokenMw(), oauth_server.ExchangeToken)...)
				_oauth.GET("/userinfo", append(_getuserinfoMw(), oauth_server.GetUserInfo)...)
				_oauth.POST("/revoke", append(_revoketokenMw(), oauth_server.RevokeToken)...)
				{
					_authorize := _oauth.Group("/authorize")
					_authorize.POST("/approve", append(_approveauthorizeMw(), oauth_server.ApproveAuthorize)...)
				}
			}
		}
	}
}
