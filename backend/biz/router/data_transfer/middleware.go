package data_transfer

import (
	"Printf/backend_template/biz/middleware"

	"github.com/cloudwego/hertz/pkg/app"
)

func rootMw() []app.HandlerFunc {
	return nil
}

func _apiMw() []app.HandlerFunc {
	return nil
}

func _v1Mw() []app.HandlerFunc {
	return nil
}

func _adminMw() []app.HandlerFunc {
	// hz 生成的中间件桩默认返回 nil，这一组一直没人填 —— 导致 /api/v1/admin/data/*
	// （数据导出/导入/表结构/模板）从公网无需任何令牌即可访问。
	// 前端调用方本来就带管理员令牌，挂上不影响既有功能。
	return []app.HandlerFunc{middleware.AdminJWTAuth()}
}

func _dataMw() []app.HandlerFunc {
	// 不用再挂鉴权：hertz 的分组中间件是**继承**的，_data 组建在 _admin 组之下，
	// _adminMw 里的 AdminJWTAuth 已经覆盖到本组全部路由。这里再挂一次会让
	// 同一个中间件在一次请求里跑两遍（多解一次 JWT、多查一次管理员），
	// 而且两份上下文写入相互覆盖，排查起来很费劲。
	return nil
}

func _templateMw() []app.HandlerFunc {
	// your code...
	return nil
}

func _listtemplateMw() []app.HandlerFunc {
	return nil
}

func _gettemplateMw() []app.HandlerFunc {
	return nil
}

func _createtemplateMw() []app.HandlerFunc {
	return nil
}

func _updatetemplateMw() []app.HandlerFunc {
	return nil
}

func _deletetemplateMw() []app.HandlerFunc {
	return nil
}

func _gettableschemaMw() []app.HandlerFunc {
	return nil
}

func _exportdataMw() []app.HandlerFunc {
	return nil
}

func _importMw() []app.HandlerFunc {
	return nil
}

func _importpreviewMw() []app.HandlerFunc {
	return nil
}

func _importconfirmMw() []app.HandlerFunc {
	return nil
}

func _template0Mw() []app.HandlerFunc {
	// your code...
	return nil
}
