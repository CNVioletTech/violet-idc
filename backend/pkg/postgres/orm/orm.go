package orm

import (
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

type Orm[T any] struct {
	Client *postgres.Postgres
	Data   *T
	PkVal  any

	where []pgq.SQLizer
}

func Model[T any](c *postgres.Postgres) *Orm[T] {
	var data T
	return &Orm[T]{Client: c, Data: &data}
}

func (m *Orm[T]) Load(data *T) *Orm[T] {
	m.Data = data
	return m
}

// Pk 设置主键值
func (m *Orm[T]) Pk(value any) *Orm[T] {
	m.PkVal = value
	return m
}

// Where 条件
func (m *Orm[T]) Where(where []pgq.SQLizer) *Orm[T] {
	m.where = where
	return m
}
