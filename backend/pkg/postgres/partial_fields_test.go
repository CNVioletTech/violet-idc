package postgres

import (
	"context"
	"os"
	"testing"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEntity 测试用的实体结构体（模拟完整的entity）
type TestEntity struct {
	ID          int64  `db:"id" json:"id"`
	Name        string `db:"name" json:"name"`
	Email       string `db:"email" json:"email"`
	Phone       string `db:"phone" json:"phone"`
	Address     string `db:"address" json:"address"`
	City        string `db:"city" json:"city"`
	Country     string `db:"country" json:"country"`
	ZipCode     string `db:"zip_code" json:"zip_code"`
	Description string `db:"description" json:"description"`
	Status      int    `db:"status" json:"status"`
}

func getTestPool(t *testing.T) *pgxpool.Pool {
	// 从环境变量获取数据库连接字符串
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"
	}

	pool, err := pgxpool.New(context.Background(), dbURL)
	if err != nil {
		t.Skipf("skip: cannot connect to database: %v", err)
	}

	// 测试连接
	if err := pool.Ping(context.Background()); err != nil {
		t.Skipf("skip: database ping failed: %v", err)
	}

	return pool
}

func setupTestTable(t *testing.T) *pgxpool.Pool {
	pool := getTestPool(t)

	ctx := context.Background()

	// 创建测试表
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS test_partial_fields (
			id SERIAL PRIMARY KEY,
			name VARCHAR(100) NOT NULL,
			email VARCHAR(100) NOT NULL,
			phone VARCHAR(20),
			address TEXT,
			city VARCHAR(50),
			country VARCHAR(50),
			zip_code VARCHAR(20),
			description TEXT,
			status INTEGER DEFAULT 1
		)
	`)
	require.NoError(t, err, "创建测试表失败")

	// 清空并插入测试数据
	_, err = pool.Exec(ctx, "TRUNCATE TABLE test_partial_fields RESTART IDENTITY")
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		INSERT INTO test_partial_fields (name, email, phone, address, city, country, zip_code, description, status)
		VALUES 
			('张三', 'zhangsan@example.com', '13800138000', '北京市朝阳区', '北京', '中国', '100000', '测试用户1', 1),
			('李四', 'lisi@example.com', '13900139000', '上海市浦东新区', '上海', '中国', '200000', '测试用户2', 1),
			('王五', 'wangwu@example.com', '13700137000', '广州市天河区', '广州', '中国', '510000', '测试用户3', 2)
	`)
	require.NoError(t, err, "插入测试数据失败")

	return pool
}

func teardownTestTable(t *testing.T, pool *pgxpool.Pool) {
	ctx := context.Background()

	// 删除测试表
	_, err := pool.Exec(ctx, "DROP TABLE IF EXISTS test_partial_fields")
	assert.NoError(t, err, "删除测试表失败")

	pool.Close()
}

// TestSelectPartialFields_PartialColumns 测试查询部分字段并扫描到完整结构体
func TestSelectPartialFields_PartialColumns(t *testing.T) {
	pool := setupTestTable(t)
	defer teardownTestTable(t, pool)

	ctx := context.Background()

	// 只查询 id, name, email 三个字段
	sb := pgq.Select("id", "name", "email").
		From("test_partial_fields").
		Where(pgq.Expr("status = ?", 1)).
		OrderBy("id")

	results, _ := SelectPartialFields[TestEntity](ctx, pool, sb)

	require.Len(t, results, 2, "应该查询到2条状态为1的记录")

	// 验证第一条记录
	assert.Equal(t, int64(1), results[0].ID)
	assert.Equal(t, "张三", results[0].Name)
	assert.Equal(t, "zhangsan@example.com", results[0].Email)

	// 验证未查询的字段为零值
	assert.Empty(t, results[0].Phone, "phone字段应为空字符串（零值）")
	assert.Empty(t, results[0].Address, "address字段应为空字符串（零值）")
	assert.Empty(t, results[0].City, "city字段应为空字符串（零值）")
	assert.Empty(t, results[0].Country, "country字段应为空字符串（零值）")
	assert.Empty(t, results[0].ZipCode, "zip_code字段应为空字符串（零值）")
	assert.Empty(t, results[0].Description, "description字段应为空字符串（零值）")
	assert.Equal(t, 0, results[0].Status, "status字段应为0（零值）")

	// 验证第二条记录
	assert.Equal(t, int64(2), results[1].ID)
	assert.Equal(t, "李四", results[1].Name)
	assert.Equal(t, "lisi@example.com", results[1].Email)
}

// TestGetPartialFields_SingleRow 测试查询单条记录的部分字段
func TestGetPartialFields_SingleRow(t *testing.T) {
	pool := setupTestTable(t)
	defer teardownTestTable(t, pool)

	ctx := context.Background()

	// 只查询 id, name, city 三个字段
	sb := pgq.Select("id", "name", "city").
		From("test_partial_fields").
		Where(pgq.Expr("id = ?", 3))

	result, _ := GetPartialFields[TestEntity](ctx, pool, sb)

	require.NotNil(t, result)

	// 验证查询到的字段
	assert.Equal(t, int64(3), result.ID)
	assert.Equal(t, "王五", result.Name)
	assert.Equal(t, "广州", result.City)

	// 验证未查询的字段为零值
	assert.Empty(t, result.Email)
	assert.Empty(t, result.Phone)
	assert.Empty(t, result.Address)
	assert.Empty(t, result.Country)
	assert.Empty(t, result.ZipCode)
	assert.Empty(t, result.Description)
	assert.Equal(t, 0, result.Status)
}

// TestSelectPartialFields_AllFields 测试查询所有字段（验证完整功能）
func TestSelectPartialFields_AllFields(t *testing.T) {
	pool := setupTestTable(t)
	defer teardownTestTable(t, pool)

	ctx := context.Background()

	// 查询所有字段
	sb := pgq.Select("*").
		From("test_partial_fields").
		Where(pgq.Expr("id = ?", 1))

	results, _ := SelectPartialFields[TestEntity](ctx, pool, sb)

	require.Len(t, results, 1)

	// 验证所有字段都有值
	assert.Equal(t, int64(1), results[0].ID)
	assert.Equal(t, "张三", results[0].Name)
	assert.Equal(t, "zhangsan@example.com", results[0].Email)
	assert.Equal(t, "13800138000", results[0].Phone)
	assert.Equal(t, "北京市朝阳区", results[0].Address)
	assert.Equal(t, "北京", results[0].City)
	assert.Equal(t, "中国", results[0].Country)
	assert.Equal(t, "100000", results[0].ZipCode)
	assert.Equal(t, "测试用户1", results[0].Description)
	assert.Equal(t, 1, results[0].Status)
}

// TestSelectPartialFields_NoRows 测试查询不到数据的情况
func TestSelectPartialFields_NoRows(t *testing.T) {
	pool := setupTestTable(t)
	defer teardownTestTable(t, pool)

	ctx := context.Background()

	sb := pgq.Select("id", "name").
		From("test_partial_fields").
		Where(pgq.Expr("id = ?", 9999))

	results, _ := SelectPartialFields[TestEntity](ctx, pool, sb)

	assert.Empty(t, results, "应该返回空切片")
}

// TestGetPartialFields_NoRows 测试单条查询不到数据的情况
func TestGetPartialFields_NoRows(t *testing.T) {
	pool := setupTestTable(t)
	defer teardownTestTable(t, pool)

	ctx := context.Background()

	sb := pgq.Select("id", "name").
		From("test_partial_fields").
		Where(pgq.Expr("id = ?", 9999))

	result, _ := GetPartialFields[TestEntity](ctx, pool, sb)

	assert.Nil(t, result)
}

// TestSelectPartialFields_MixedFields 测试混合字段查询（部分在中间）
func TestSelectPartialFields_MixedFields(t *testing.T) {
	pool := setupTestTable(t)
	defer teardownTestTable(t, pool)

	ctx := context.Background()

	// 查询首尾和中间的字段
	sb := pgq.Select("id", "email", "city", "status").
		From("test_partial_fields").
		Where(pgq.Expr("status = ?", 2))

	results, _ := SelectPartialFields[TestEntity](ctx, pool, sb)

	require.Len(t, results, 1)

	// 验证查询到的字段
	assert.Equal(t, int64(3), results[0].ID)
	assert.Equal(t, "wangwu@example.com", results[0].Email)
	assert.Equal(t, "广州", results[0].City)
	assert.Equal(t, 2, results[0].Status)

	// 验证未查询的字段为零值
	assert.Empty(t, results[0].Name)
	assert.Empty(t, results[0].Phone)
	assert.Empty(t, results[0].Address)
	assert.Empty(t, results[0].Country)
	assert.Empty(t, results[0].ZipCode)
	assert.Empty(t, results[0].Description)
}
