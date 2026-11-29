package orm

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Column 表示查询字段
type Column struct {
	Name      string
	Alias     string
	TableName string
	IsRaw     bool
}

// Aggregate 聚合函数类型
type Aggregate struct {
	Function string // COUNT, SUM, AVG, MAX, MIN
	Column   string
	Alias    string
}

// Selector 查询操作结构体
type Selector[T any] struct {
	client     *postgres.Postgres
	schema     *postgres.TableSchema
	columns    []Column
	where      []pgq.SQLizer
	orderBy    []string
	limit      uint64
	offset     uint64
	joins      []Join
	relations  map[string]*postgres.Relation
	aggregates []Aggregate
	groupBy    []string
}

// Join 表示关联查询
type Join struct {
	Type      string // LEFT, RIGHT, INNER
	Table     string
	Condition string
	Alias     string
}

// Relation 表示关联关系
type Relation struct {
	Type       RelationType // hasOne, hasMany, belongsTo
	LocalKey   string
	ForeignKey string
	Target     string
}
type RelationType string

const (
	RelationTypeHasOne    RelationType = "hasOne"
	RelationTypeHasMany   RelationType = "hasMany"
	RelationTypebelongsTo RelationType = "belongsTo"
)

// Select 初始化查询
func (m *Orm[T]) Select(cols ...interface{}) *Selector[T] {
	schema := postgres.GetSchema(m.Data)
	selector := &Selector[T]{
		client:    m.Client,
		schema:    schema,
		where:     m.where,
		relations: schema.Relations,
	}

	// 处理字段选择
	if len(cols) == 0 {
		// 默认选择所有字段
		for _, field := range schema.Fields {
			selector.columns = append(selector.columns, Column{
				Name:      field.ColumnName,
				TableName: schema.TableName,
			})
		}
	} else {
		selector.processColumns(cols...)
	}

	// 增加快速主键查询
	if schema.PrimaryKey != nil && !postgres.IsZeroValue(m.PkVal) {
		selector.where = append(selector.where, pgq.Eq{schema.PrimaryKey.ColumnName: m.PkVal})
	}

	return selector
}

// processColumns 处理字段选择
func (s *Selector[T]) processColumns(cols ...interface{}) {
	for _, col := range cols {
		switch v := col.(type) {
		case string:
			// 处理简单字段名
			s.columns = append(s.columns, Column{
				Name:      v,
				TableName: s.schema.TableName,
			})
		case Column:
			// 处理完整字段定义
			s.columns = append(s.columns, v)
		case func(*Selector[T]):
			// 处理子查询
			v(s)
		}
	}
}

// With 预加载关联
func (s *Selector[T]) With(relations ...string) *Selector[T] {
	for _, relation := range relations {
		if rel, ok := s.relations[relation]; ok {
			s.addJoin(rel)
		}
	}
	return s
}

// addJoin 添加关联查询
func (s *Selector[T]) addJoin(rel *postgres.Relation) {
	join := Join{
		Type:  "LEFT",
		Table: rel.Target,
		Condition: fmt.Sprintf("%s.%s = %s.%s",
			s.schema.TableName, rel.LocalKey,
			rel.Target, rel.ForeignKey),
	}
	s.joins = append(s.joins, join)
}

// Join 添加连接
func (s *Selector[T]) Join(join Join) *Selector[T] {
	s.joins = append(s.joins, join)
	return s
}

// Where 添加条件
func (s *Selector[T]) Where(cond pgq.SQLizer) *Selector[T] {
	s.where = append(s.where, cond)
	return s
}

// OrderBy 添加排序
func (s *Selector[T]) OrderBy(clauses ...string) *Selector[T] {
	s.orderBy = append(s.orderBy, clauses...)
	return s
}

// Limit 设置限制
func (s *Selector[T]) Limit(limit uint64) *Selector[T] {
	s.limit = limit
	return s
}

// Page 分页
func (s *Selector[T]) Page(page, size uint64) *Selector[T] {
	if page < 1 {
		page = 1
	}
	s.limit = size
	s.offset = (page - 1) * size
	return s
}

// Offset 设置偏移
func (s *Selector[T]) Offset(offset uint64) *Selector[T] {
	s.offset = offset
	return s
}

// Aggregate 添加聚合函数
func (s *Selector[T]) Aggregate(agg Aggregate) *Selector[T] {
	s.aggregates = append(s.aggregates, agg)
	return s
}

// GroupBy 添加分组
func (s *Selector[T]) GroupBy(columns ...string) *Selector[T] {
	s.groupBy = append(s.groupBy, columns...)
	return s
}

// In 添加IN条件
func (s *Selector[T]) In(column string, values ...interface{}) *Selector[T] {
	// 使用pgq.Expr来构建IN条件
	placeholders := make([]string, len(values))
	for i := range values {
		placeholders[i] = "?"
	}
	expr := fmt.Sprintf("%s IN (%s)", column, strings.Join(placeholders, ", "))
	s.where = append(s.where, pgq.Expr(expr, values...))
	return s
}

// NotIn 添加NOT IN条件
func (s *Selector[T]) NotIn(column string, values ...interface{}) *Selector[T] {
	// pgq中没有直接的NotIn，我们使用NOT (column IN (...))
	inCondition := pgq.Eq{column: values}
	s.where = append(s.where, pgq.Expr("NOT (?)", inCondition))
	return s
}

// Like 添加LIKE条件
func (s *Selector[T]) Like(column string, pattern string) *Selector[T] {
	s.where = append(s.where, pgq.Expr(column+" LIKE ?", pattern))
	return s
}

// NotLike 添加NOT LIKE条件
func (s *Selector[T]) NotLike(column string, pattern string) *Selector[T] {
	s.where = append(s.where, pgq.Expr(column+" NOT LIKE ?", pattern))
	return s
}

// IsNull 添加IS NULL条件
func (s *Selector[T]) IsNull(column string) *Selector[T] {
	s.where = append(s.where, pgq.Expr(column+" IS NULL"))
	return s
}

// IsNotNull 添加IS NOT NULL条件
func (s *Selector[T]) IsNotNull(column string) *Selector[T] {
	s.where = append(s.where, pgq.Expr(column+" IS NOT NULL"))
	return s
}

// Between 添加BETWEEN条件
func (s *Selector[T]) Between(column string, start, end interface{}) *Selector[T] {
	s.where = append(s.where, pgq.Expr(column+" BETWEEN ? AND ?", start, end))
	return s
}

// NotBetween 添加NOT BETWEEN条件
func (s *Selector[T]) NotBetween(column string, start, end interface{}) *Selector[T] {
	s.where = append(s.where, pgq.Expr(column+" NOT BETWEEN ? AND ?", start, end))
	return s
}

// Gt 添加大于条件
func (s *Selector[T]) Gt(column string, value interface{}) *Selector[T] {
	s.where = append(s.where, pgq.Gt{column: value})
	return s
}

// Gte 添加大于等于条件
func (s *Selector[T]) Gte(column string, value interface{}) *Selector[T] {
	s.where = append(s.where, pgq.GtOrEq{column: value})
	return s
}

// Lt 添加小于条件
func (s *Selector[T]) Lt(column string, value interface{}) *Selector[T] {
	s.where = append(s.where, pgq.Lt{column: value})
	return s
}

// Lte 添加小于等于条件
func (s *Selector[T]) Lte(column string, value interface{}) *Selector[T] {
	s.where = append(s.where, pgq.LtOrEq{column: value})
	return s
}

// Eq 添加等于条件
func (s *Selector[T]) Eq(column string, value interface{}) *Selector[T] {
	s.where = append(s.where, pgq.Eq{column: value})
	return s
}

// Count 获取记录数
func (s *Selector[T]) Count() (int64, error) {
	sb := pgq.Select("COUNT(*)").From(s.schema.TableName)

	if len(s.where) > 0 {
		sb = sb.Where(pgq.And(s.where))
	}

	var count int64
	err := s.client.Get(sb, &count)
	return count, err
}

// Sum 计算总和
func (s *Selector[T]) Sum(column string) (float64, error) {
	sb := pgq.Select(fmt.Sprintf("SUM(%s)", column)).From(s.schema.TableName)

	if len(s.where) > 0 {
		sb = sb.Where(pgq.And(s.where))
	}

	var sum float64
	err := s.client.Get(sb, &sum)
	return sum, err
}

// Avg 计算平均值
func (s *Selector[T]) Avg(column string) (float64, error) {
	sb := pgq.Select(fmt.Sprintf("AVG(%s)", column)).From(s.schema.TableName)

	if len(s.where) > 0 {
		sb = sb.Where(pgq.And(s.where))
	}

	var avg float64
	err := s.client.Get(sb, &avg)
	return avg, err
}

// Max 获取最大值
func (s *Selector[T]) Max(column string) (interface{}, error) {
	sb := pgq.Select(fmt.Sprintf("MAX(%s)", column)).From(s.schema.TableName)

	if len(s.where) > 0 {
		sb = sb.Where(pgq.And(s.where))
	}

	var max interface{}
	err := s.client.Get(sb, &max)
	return max, err
}

// Min 获取最小值
func (s *Selector[T]) Min(column string) (interface{}, error) {
	sb := pgq.Select(fmt.Sprintf("MIN(%s)", column)).From(s.schema.TableName)

	if len(s.where) > 0 {
		sb = sb.Where(pgq.And(s.where))
	}

	var min interface{}
	err := s.client.Get(sb, &min)
	return min, err
}

// Get 获取多条记录
func (s *Selector[T]) Get() ([]T, error) {
	sb := s.buildSelectQuery()
	results, err := SelectAllBuilder[T](context.Background(), s.client.Pool, sb)
	if err != nil {
		return nil, err
	}

	// 加载关联数据
	if err := s.loadRelations(&results); err != nil {
		return nil, err
	}

	return results, nil
}

// One 获取单条记录
func (s *Selector[T]) One() (*T, error) {
	sb := s.buildSelectQuery().Limit(1)
	return SelectBuilder[T](context.Background(), s.client.Pool, sb)
}

// buildSelectQuery 构建查询
func (s *Selector[T]) buildSelectQuery() pgq.SelectBuilder {
	// 构建列名
	var columnStrings []string

	// 添加普通列
	for _, col := range s.columns {
		columnStr := col.Name
		if col.TableName != "" {
			columnStr = col.TableName + "." + columnStr
		}
		if col.Alias != "" {
			columnStr = columnStr + " AS " + col.Alias
		}
		columnStrings = append(columnStrings, columnStr)
	}

	// 添加聚合函数
	for _, agg := range s.aggregates {
		columnStr := agg.Function + "(" + agg.Column + ")"
		if agg.Alias != "" {
			columnStr = columnStr + " AS " + agg.Alias
		}
		columnStrings = append(columnStrings, columnStr)
	}

	query := pgq.Select(columnStrings...).From(s.schema.TableName)

	// 添加JOIN
	for _, join := range s.joins {
		joinStr := join.Type + " JOIN " + join.Table + " ON " + join.Condition
		query = query.Join(joinStr)
	}

	// 添加WHERE条件
	if len(s.where) > 0 {
		query = query.Where(pgq.And(s.where))
	}

	// 添加GROUP BY
	if len(s.groupBy) > 0 {
		query = query.GroupBy(s.groupBy...)
	}

	// 添加ORDER BY
	if len(s.orderBy) > 0 {
		query = query.OrderBy(s.orderBy...)
	}

	// 添加LIMIT和OFFSET
	if s.limit > 0 {
		query = query.Limit(s.limit)
	}
	if s.offset > 0 {
		query = query.Offset(s.offset)
	}

	return query
}

// loadRelations 加载关联数据
func (s *Selector[T]) loadRelations(results *[]T) error {
	if len(*results) == 0 {
		return nil
	}

	// 使用unsafe快速获取主键值列表
	pkValues := make([]interface{}, 0, len(*results))
	for _, result := range *results {
		pkValue := UnsafeGetPrimaryKeyValue(result, s.schema)
		if pkValue != nil {
			pkValues = append(pkValues, pkValue)
		}
	}

	// 加载每个关联
	for relationName, relation := range s.relations {
		if err := s.loadRelation(relationName, relation, results, pkValues); err != nil {
			return err
		}
	}

	return nil
}

// loadRelation 加载单个关联
func (s *Selector[T]) loadRelation(relationName string, relation *postgres.Relation, results *[]T, pkValues []interface{}) error {
	// 构建关联查询
	query := pgq.Select("*").
		From(relation.Target).
		Where(pgq.Eq{relation.ForeignKey: pkValues})

	// 执行查询
	var relatedData interface{}
	var err error

	switch relation.Type {
	case postgres.HasOne, postgres.BelongsTo:
		// 一对一关系
		relatedData, err = SelectBuilder[map[string]interface{}](
			context.Background(),
			s.client.Pool,
			query,
		)
	case postgres.HasMany:
		// 一对多关系
		relatedData, err = SelectAllBuilder[[]map[string]interface{}](
			context.Background(),
			s.client.Pool,
			query,
		)
	default:
		return fmt.Errorf("不支持的关联类型: %s", relation.Type)
	}

	if err != nil {
		return err
	}

	// 将关联数据填充到结果中
	return s.fillRelationData(relationName, relation, results, relatedData)
}

// fillRelationData 填充关联数据
func (s *Selector[T]) fillRelationData(relationName string, relation *postgres.Relation, results *[]T, relatedData interface{}) error {
	// 创建外键到关联数据的映射
	relationMap := make(map[interface{}]interface{})

	switch relation.Type {
	case postgres.HasOne, postgres.BelongsTo:
		// 一对一关系
		data := relatedData.([]map[string]interface{})
		for _, item := range data {
			relationMap[item[relation.ForeignKey]] = item
		}
	case postgres.HasMany:
		// 一对多关系
		data := relatedData.([]map[string]interface{})
		for _, item := range data {
			fk := item[relation.ForeignKey]
			if _, ok := relationMap[fk]; !ok {
				relationMap[fk] = make([]map[string]interface{}, 0)
			}
			relationMap[fk] = append(relationMap[fk].([]map[string]interface{}), item)
		}
	}

	// 填充数据
	for i := range *results {
		// 使用unsafe快速获取主键值
		pkValue := UnsafeGetPrimaryKeyValue((*results)[i], s.schema)
		if pkValue == nil {
			continue
		}

		val := reflect.ValueOf((*results)[i])
		if val.Kind() == reflect.Ptr {
			val = val.Elem()
		}

		// 获取关联字段
		relationField := val.FieldByName(relationName)
		if !relationField.IsValid() || !relationField.CanSet() {
			continue
		}

		// 设置关联数据
		if relatedValue, ok := relationMap[pkValue]; ok {
			relationField.Set(reflect.ValueOf(relatedValue))
		}
	}

	return nil
}

// Transaction 事务接口
type Transaction interface {
	Commit(context.Context) error
	Rollback(context.Context) error
}

// Begin 开始事务
func (m *Orm[T]) Begin() (Transaction, error) {
	tx, err := m.Client.Pool.Begin(context.Background())
	if err != nil {
		return nil, err
	}
	return tx, nil
}

// WithTransaction 在事务中执行操作
func (m *Orm[T]) WithTransaction(fn func(Transaction) error) error {
	tx, err := m.Begin()
	if err != nil {
		return err
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(context.Background())
			panic(p)
		}
	}()

	if err := fn(tx); err != nil {
		_ = tx.Rollback(context.Background())
		return err
	}

	return tx.Commit(context.Background())
}

// SelectBuilder 单条查询
func SelectBuilder[T any](ctx context.Context, db *pgxpool.Pool, query pgq.SelectBuilder) (*T, error) {
	sql, args, err := query.SQL()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil, err
	}
	result, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[T])
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil, err
	}
	return &result, nil
}

// SelectAllBuilder 多条查询
func SelectAllBuilder[T any](ctx context.Context, db *pgxpool.Pool, query pgq.SelectBuilder) ([]T, error) {
	sql, args, err := query.SQL()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil, err
	}
	results, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[T])
	if err != nil {
		postgres.ExecErr(err, "", sql, args)
		return nil, err
	}
	return results, nil
}
