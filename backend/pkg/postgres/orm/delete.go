package orm

import (
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// Deleter 删除操作结构体
type Deleter struct {
	client *postgres.Postgres
	schema *postgres.TableSchema
	where  []pgq.SQLizer
}

// Delete 删除
func (m *Orm[T]) Delete() *Deleter {
	return m.buildDeleter()
}

// Where 额外条件
func (d *Deleter) Where(cond pgq.Eq) *Deleter {
	d.where = append(d.where, cond)
	return d
}

// Run 执行删除
func (d *Deleter) Run() (int64, error) {
	query := pgq.Delete(d.schema.TableName).Where(pgq.And(d.where))
	return d.client.Delete(query)
}

func (m *Orm[T]) buildDeleter() *Deleter {
	schema := postgres.GetSchema(m.Data)
	deleter := &Deleter{
		client: m.Client,
		schema: schema,
		where:  m.where,
	}

	if schema.PrimaryKey != nil {
		var pkVal any
		if (m.PkVal == nil || postgres.IsZeroValue(m.PkVal)) && m.Data != nil {
			pkVal = UnsafeGetPrimaryKeyValue(m.Data, schema)
		} else {
			pkVal = m.PkVal
		}
		deleter.where = append(deleter.where, pgq.Eq{schema.PrimaryKey.ColumnName: pkVal})
	}

	return deleter
}
