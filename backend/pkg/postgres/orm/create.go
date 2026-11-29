package orm

import (
	"context"
	"fmt"
	"reflect"
	"unsafe"

	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// Inserter 插入操作结构体
type Inserter[T any] struct {
	client *postgres.Postgres
	schema *postgres.TableSchema
	values map[string]any
}

// Create 创建单条记录
func (m *Orm[T]) Create() (int64, error) {
	return m.buildInserter().Run()
}

// CreateReturning 创建单条记录并返回插入的数据
func (m *Orm[T]) CreateReturning() (*T, error) {
	return m.buildInserter().RunReturning()
}

// Run 执行插入，返回影响的行数
func (i *Inserter[T]) Run() (int64, error) {
	query := pgq.Insert(i.schema.TableName).SetMap(i.values)
	return i.client.Insert(query)
}

// RunReturning 执行插入并返回插入的记录
func (i *Inserter[T]) RunReturning(columns ...string) (*T, error) {
	if len(columns) == 0 {
		columns = []string{"*"}
	}
	query := pgq.Insert(i.schema.TableName).
		SetMap(i.values).
		Returning(columns...)

	sql, args, err := query.SQL()
	if err != nil {
		return nil, err
	}

	var result T
	err = i.client.Pool.QueryRow(context.Background(), sql, args...).Scan(&result)
	if err != nil {
		return nil, err
	}

	return &result, nil
}

// RunReturningPK 执行插入并返回主键值
func (i *Inserter[T]) RunReturningPK(pk any) error {
	if i.schema.PrimaryKey == nil {
		return fmt.Errorf("表 %s 未定义主键", i.schema.TableName)
	}

	query := pgq.Insert(i.schema.TableName).
		SetMap(i.values).
		Returning(i.schema.PrimaryKey.ColumnName)

	sql, args, err := query.SQL()
	if err != nil {
		return err
	}

	err = i.client.Pool.QueryRow(context.Background(), sql, args...).Scan(pk)
	return err
}

func (m *Orm[T]) buildInserter() *Inserter[T] {
	schema := postgres.GetSchema(m.Data)
	inserter := &Inserter[T]{
		client: m.Client,
		schema: schema,
		values: make(map[string]any),
	}

	val := reflect.ValueOf(m.Data).Elem()

	for _, field := range schema.Fields {
		if field.PrimaryKey || field.AutoIncr || field.ColumnName == "-" {
			continue
		}

		fieldPtr := unsafe.Add(val.Addr().UnsafePointer(), field.Offset)
		fieldVal := reflect.NewAt(field.GoType, fieldPtr).Elem().Interface()
		inserter.values[field.ColumnName] = fieldVal
	}

	return inserter
}
