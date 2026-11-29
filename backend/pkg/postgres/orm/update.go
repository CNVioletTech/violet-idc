package orm

import (
	"fmt"
	"reflect"
	"unsafe"

	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// Updater 更新操作结构体
type Updater struct {
	client *postgres.Postgres
	schema *postgres.TableSchema
	values map[string]any
	where  []pgq.SQLizer
}

// Update 更新
func (m *Orm[T]) Update() (int64, error) {
	return m.buildUpdater(true).Run()
}

// Save 保存
func (m *Orm[T]) Save() (int64, error) {
	return m.buildUpdater(false).Run()
}

// Updates 更新
func (m *Orm[T]) Updates(cols map[string]any) (int64, error) {
	schema := postgres.GetSchema(m.Data)
	updater := &Updater{
		client: m.Client,
		schema: schema,
		values: cols,
		where:  m.where,
	}

	// 仅支持使用 m.Pk() 设置主键
	if schema.PrimaryKey != nil && m.PkVal != nil {
		updater.where = append(updater.where, pgq.Eq{schema.PrimaryKey.ColumnName: m.PkVal})
	}

	return updater.Run()
}

// Where 额外条件
func (u *Updater) Where(cond pgq.SQLizer) *Updater {
	u.where = append(u.where, cond)
	return u
}

// Run 执行更新
//
// where 为空一律拒绝：pgq.And(nil) 生成的是不带 WHERE 的 UPDATE，
// 一次调用就会把整张表的这些列全部覆写掉（且没有任何报错）。
// 实体没有主键、或主键值为零值时就会走到这条路径上，必须挡死。
func (u *Updater) Run() (int64, error) {
	if len(u.where) == 0 {
		return 0, fmt.Errorf("orm: 拒绝执行无 WHERE 条件的 UPDATE（表 %s，会覆写整表）", u.schema.TableName)
	}
	query := pgq.Update(u.schema.TableName).SetMap(u.values).Where(pgq.And(u.where))
	return u.client.Update(query)
}

func (m *Orm[T]) buildUpdater(skipZero bool) *Updater {
	schema := postgres.GetSchema(m.Data)
	updater := &Updater{
		client: m.Client,
		schema: schema,
		values: make(map[string]any),
	}

	val := reflect.ValueOf(m.Data).Elem()

	for _, field := range schema.Fields {
		if field.PrimaryKey {
			continue
		}

		fieldPtr := unsafe.Add(val.Addr().UnsafePointer(), field.Offset)
		fieldVal := reflect.NewAt(field.GoType, fieldPtr).Elem().Interface()
		if skipZero && postgres.IsZeroValue(fieldVal) {
			continue
		}
		updater.values[field.ColumnName] = fieldVal
	}

	if schema.PrimaryKey != nil {
		var pkVal any
		if m.PkVal == nil || postgres.IsZeroValue(m.PkVal) {
			pkVal = UnsafeGetPrimaryKeyValue(m.Data, schema)
		} else {
			pkVal = m.PkVal
		}
		updater.where = append(updater.where, pgq.Eq{schema.PrimaryKey.ColumnName: pkVal})
	}

	return updater
}
