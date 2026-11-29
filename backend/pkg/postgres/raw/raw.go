package raw

import (
	"context"

	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Select 原生查询
//
// 失败不会返回 error，需要判断返回值是否为 nil
func Select[T any](db Raw, sql string, args ...any) *T {
	rows, err := db.Query(context.Background(), sql, args...)
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil
	}
	result, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[T])
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil
	}
	return &result
}

// All 原生查询
//
// 失败不会返回 error，需要判断返回值是否为 nil
func All[T any](db Raw, sql string, args ...any) []T {
	rows, err := db.Query(context.Background(), sql, args...)
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil
	}
	results, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[T])
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil
	}
	return results
}

// Delete 原生删除
//
// 失败不会返回 error
func Delete(db Raw, sql string, args ...any) bool {
	cnt, err := db.Exec(context.Background(), sql, args...)
	postgres.ExecErr(err, "", sql, args)
	return cnt.RowsAffected() >= 1
}

// Update 原生更新
//
// 失败不会返回 error
func Update(db Raw, sql string, args ...any) bool {
	cnt, err := db.Exec(context.Background(), sql, args...)
	postgres.ExecErr(err, "", sql, args)
	return cnt.RowsAffected() >= 1
}

type Raw interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, query string, args ...interface{}) (pgx.Rows, error)
	QueryRow(ctx context.Context, query string, args ...interface{}) pgx.Row
}
