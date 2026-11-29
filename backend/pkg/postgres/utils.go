package postgres

import (
	"database/sql"
	"errors"
	"reflect"
	"strings"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype"
)

// Types 注册自定义类型
func Types(codec pgtype.Codec, name string, oid uint32) *pgtype.Type {
	return &pgtype.Type{
		Codec: codec,
		Name:  name,
		OID:   oid,
	}
}

// ExecErr 数据表错误统一处理 无错误返回 true。
//
// model 是调用方传进来的 SQL 参数值，**故意不再打印**：
// 它里面是明文密码、身份证号、令牌、支付流水这类原始入参，
// 一旦某条 SQL 报错就会被整行写进 app.log，而日志的访问面比数据库大得多
// （运维、日志采集、备份都能看到），等于把加密存储的字段又以明文落了一份。
// 定位问题需要的是「哪条 SQL + 什么错」，参数值不是必需的；
// 真要看参数请在开发环境用 DBLog（APP_OBSERVABILITY_DB_LOG_*，带脱敏开关）。
// 保留这个变参只是为了不动 20 多处调用点的签名。
func ExecErr(err error, table, action string, model ...any) bool {
	_ = model
	if err != nil {
		if strings.HasPrefix(err.Error(), "ERROR: failed to connect to") {
			return false
		}
		if !errors.Is(err, sql.ErrNoRows) && !strings.HasPrefix(err.Error(), "ERROR: duplicate key") {
			hlog.Errorf("【%s】<%s>错误: %v\n", table, action, GetFormatTrace(err, 5, false, false))
		}
		return false
	}
	return true
}

func IsZeroValue(value any) bool {
	switch v := value.(type) {
	case int:
		return v == 0
	case int8:
		return v == 0
	case int16:
		return v == 0
	case int32:
		return v == 0
	case int64:
		return v == 0
	case uint:
		return v == 0
	case uint8:
		return v == 0
	case uint16:
		return v == 0
	case uint32:
		return v == 0
	case uint64:
		return v == 0
	case float32:
		return v == 0
	case float64:
		return v == 0
	case bool:
		return !v
	case string:
		return v == ""
	default:
		return reflect.ValueOf(value).IsZero()
	}
}

// FuzzWhere 生成多字段模糊查询条件
func FuzzWhere(keyword string, fields ...string) pgq.SQLizer {
	if keyword == "" || len(fields) == 0 {
		return pgq.Expr("1=1")
	}

	pattern := "%" + keyword + "%"
	var conditions []string
	var args []interface{}

	for _, field := range fields {
		conditions = append(conditions, field+" ILIKE ?")
		args = append(args, pattern)
	}

	// OR 链必须整体括起来：调用方几乎总是把它 AND 到其它条件上
	// （tenant_id = ?、deleted_at IS NULL 之类），不加括号时
	// `a AND b ILIKE ? OR c ILIKE ?` 会按 AND 优先结合，
	// 变成"命中 c 的行无视租户/软删过滤一律返回"——跨租户越权读。
	return pgq.Expr("("+strings.Join(conditions, " OR ")+")", args...)
}

// FuzzWherePtr 针对指针类型关键词的便捷方法
func FuzzWherePtr(keyword *string, fields ...string) pgq.SQLizer {
	if keyword == nil || *keyword == "" {
		return pgq.Expr("1=1")
	}
	return FuzzWhere(*keyword, fields...)
}
