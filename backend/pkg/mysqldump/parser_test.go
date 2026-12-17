package mysqldump

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleDump = `-- MySQL dump 10.13  Distrib 5.7.44, for Linux (x86_64)
--
-- Host: localhost    Database: legacy_finance
/*!40101 SET @OLD_CHARACTER_SET_CLIENT=@@CHARACTER_SET_CLIENT */;
/*!40101 SET NAMES utf8mb4 */;
SET SQL_MODE = "NO_AUTO_VALUE_ON_ZERO";
# hash comment
DROP TABLE IF EXISTS ` + "`shd_clients`" + `;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
CREATE TABLE ` + "`shd_clients`" + ` (
  ` + "`id`" + ` int(11) unsigned NOT NULL AUTO_INCREMENT COMMENT '用户ID',
  ` + "`username`" + ` varchar(100) NOT NULL DEFAULT '' COMMENT '客户名; 带分号',
  ` + "`credit`" + ` decimal(10,2) NOT NULL DEFAULT '0.00',
  ` + "`notes`" + ` text,
  ` + "`api_open`" + ` tinyint(1) NOT NULL DEFAULT '0' COMMENT 'It''s a flag (1=on)',
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`idx_name`" + ` (` + "`username`" + `(20))
) ENGINE=InnoDB AUTO_INCREMENT=700 DEFAULT CHARSET=utf8mb4 COMMENT='客户表';
/*!40101 SET character_set_client = @saved_cs_client */;
LOCK TABLES ` + "`shd_clients`" + ` WRITE;
/*!40000 ALTER TABLE ` + "`shd_clients`" + ` DISABLE KEYS */;
INSERT INTO ` + "`shd_clients`" + ` VALUES (1,'张三',12.50,NULL,1),(2,'O\'Brien ''q''',-3.00,'line1\nline2 \\ back; semi ) paren',0),(3,'',0.00,_binary 'bin\'x',0),(4,'hex',1,0x414243,0);
/*!40000 ALTER TABLE ` + "`shd_clients`" + ` ENABLE KEYS */;
UNLOCK TABLES;
CREATE TABLE ` + "`shd_activity_log`" + ` (
  ` + "`id`" + ` int(11) NOT NULL,
  ` + "`msg`" + ` text
) ENGINE=InnoDB;
INSERT INTO ` + "`shd_activity_log`" + ` VALUES (1,'skip ; me'),(2,'and me');
CREATE TABLE IF NOT EXISTS ` + "`pma_style`" + ` (
  ` + "`a`" + ` int(11) DEFAULT NULL,
  ` + "`b`" + ` varchar(10) DEFAULT NULL,
  ` + "`c`" + ` int(11) DEFAULT NULL
);
INSERT INTO ` + "`pma_style`" + ` (` + "`b`" + `, ` + "`a`" + `) VALUES
('x', 1),
('y', NULL);
INSERT INTO ` + "`nocreate`" + ` (` + "`k`" + `, ` + "`v`" + `) VALUES ('a', 1);
`

func TestParse_Sample(t *testing.T) {
	var rows []*Record
	var skipped []string
	st, err := Parse(strings.NewReader(sampleDump), Options{
		OnTable: func(tb *Table) bool { return tb.Name != "shd_activity_log" },
		OnRow:   func(r *Record) error { rows = append(rows, r); return nil },
		OnSkipped: func(table string, n int64) {
			skipped = append(skipped, table)
			if n <= 0 {
				t.Errorf("skipped bytes = %d", n)
			}
		},
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if st.Tables != 4 {
		t.Fatalf("Tables = %d", st.Tables)
	}
	if strings.Join(skipped, ",") != "shd_activity_log" {
		t.Fatalf("skipped = %v", skipped)
	}
	if len(rows) != 7 {
		t.Fatalf("rows = %d", len(rows))
	}
	// 列与注释
	tb := rows[0].Table
	if tb.Name != "shd_clients" || len(tb.Columns) != 5 || tb.Columns[0].Type != "int(11) unsigned" || tb.Columns[2].Type != "decimal(10,2)" {
		t.Fatalf("table = %+v", tb)
	}
	if tb.Columns[1].Comment != "客户名; 带分号" || tb.Columns[4].Comment != "It's a flag (1=on)" {
		t.Fatalf("comments = %q / %q", tb.Columns[1].Comment, tb.Columns[4].Comment)
	}
	// 值：转义、双写引号、NULL、负数、_binary、hex
	r := rows[0]
	if r.Int("id") != 1 || r.Str("username") != "张三" || r.Float("credit") != 12.5 || !r.IsNull("notes") || r.Int("api_open") != 1 {
		t.Fatalf("row0 = %v", r.Map())
	}
	r = rows[1]
	if r.Str("username") != "O'Brien 'q'" || r.Float("credit") != -3 || r.Str("notes") != "line1\nline2 \\ back; semi ) paren" {
		t.Fatalf("row1 = %v", r.Map())
	}
	if rows[2].Str("notes") != "bin'x" {
		t.Fatalf("row2 notes = %q", rows[2].Str("notes"))
	}
	if rows[3].Str("notes") != "ABC" {
		t.Fatalf("row3 hex = %q", rows[3].Str("notes"))
	}
	// phpMyAdmin 列清单式 INSERT：按列名对位，缺的列是 NULL
	r = rows[4]
	if r.Table.Name != "pma_style" || r.Int("a") != 1 || r.Str("b") != "x" || !r.IsNull("c") {
		t.Fatalf("pma row0 = %v", r.Map())
	}
	if r = rows[5]; !r.IsNull("a") || r.Str("b") != "y" {
		t.Fatalf("pma row1 = %v", r.Map())
	}
	// 没有 CREATE TABLE 的表：用列清单当结构
	if r = rows[6]; r.Table.Name != "nocreate" || r.Str("k") != "a" || r.Int("v") != 1 {
		t.Fatalf("nocreate = %v", r.Map())
	}
	if _, ok := r.Get("missing"); ok {
		t.Fatal("不存在的列应 ok=false")
	}
}

func TestParse_StopAndError(t *testing.T) {
	n := 0
	_, err := Parse(strings.NewReader(sampleDump), Options{OnRow: func(r *Record) error {
		n++
		if n == 2 {
			return ErrStop
		}
		return nil
	}})
	if err != nil || n != 2 {
		t.Fatalf("ErrStop 应静默结束: n=%d err=%v", n, err)
	}
	_, err = Parse(strings.NewReader("INSERT INTO `t` VALUES (1, 'unterminated"), Options{})
	if err == nil {
		t.Fatal("截断的备份应报错")
	}
}

func TestOpen_Formats(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "a.sql")
	if err := os.WriteFile(plain, []byte(sampleDump), 0o644); err != nil {
		t.Fatal(err)
	}
	// gzip
	gzPath := filepath.Join(dir, "a.sql.gz")
	f, _ := os.Create(gzPath)
	gw := gzip.NewWriter(f)
	_, _ = gw.Write([]byte(sampleDump))
	gw.Close()
	f.Close()
	// zip（先放一个非 sql 文件）
	zipPath := filepath.Join(dir, "a.sql.zip")
	f, _ = os.Create(zipPath)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("readme.txt")
	_, _ = w.Write([]byte("x"))
	w, _ = zw.Create("backup/a.sql")
	_, _ = w.Write([]byte(sampleDump))
	zw.Close()
	f.Close()
	// tar.gz（宝塔风格）
	tgzPath := filepath.Join(dir, "a.sql.tar.gz")
	f, _ = os.Create(tgzPath)
	gw = gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "legacy_finance.sql", Mode: 0o644, Size: int64(len(sampleDump)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(sampleDump))
	tw.Close()
	gw.Close()
	f.Close()

	for _, p := range []string{plain, gzPath, zipPath, tgzPath} {
		if !Ext(p) {
			t.Errorf("Ext(%s) 应为 true", p)
		}
		rc, err := Open(p)
		if err != nil {
			t.Fatalf("Open %s: %v", p, err)
		}
		st, err := Parse(rc, Options{})
		rc.Close()
		if err != nil || st.Rows != 9 {
			t.Fatalf("%s: rows=%d err=%v", p, st.Rows, err)
		}
	}
	if _, err := Open(filepath.Join(dir, "missing.sql")); err == nil {
		t.Fatal("不存在的文件应报错")
	}
	bad := filepath.Join(dir, "bad.zip")
	_ = os.WriteFile(bad, []byte("nope"), 0o644)
	if _, err := Open(bad); err == nil {
		t.Fatal("坏 zip 应报错")
	}
}

func BenchmarkParse(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("CREATE TABLE `t` (`id` int(11), `name` varchar(50), `notes` text);\n")
	for i := 0; i < 200; i++ {
		sb.WriteString("INSERT INTO `t` VALUES ")
		for j := 0; j < 500; j++ {
			if j > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString("(1,'name \\'x\\'','some notes with \\n newline and 中文')")
		}
		sb.WriteString(";\n")
	}
	data := sb.String()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Parse(strings.NewReader(data), Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

// oneByteReader 每次只回 1 个字节：让缓冲块边界落在**每一个**位置上，
// "反斜杠正好在块尾"这种情况必然出现。
type oneByteReader struct{ s string }

func (r *oneByteReader) Read(p []byte) (int, error) {
	if len(r.s) == 0 {
		return 0, io.EOF
	}
	p[0] = r.s[0]
	r.s = r.s[1:]
	return 1, nil
}

// 跳过的表里，字符串值带 \' 转义（邮件正文、日志里到处都是），且转义正好跨块。
// 线上真撞到的：魔方财务 2.9GB 备份从 shd_email_log 起后面的 150 张表全部"消失"，
// 探测报"认不出来源系统"——跳过逻辑把剩下的 2.6GB 都当成了一条没结束的语句。
func TestParse_SkippedTableEscapeAcrossChunk(t *testing.T) {
	// 值里的 \' 后面紧跟 ; 再跟一个真引号：转义被误判成闭合后，引号内外颠倒，
	// 后面整段（含下一张表的 CREATE）都会被当成字符串内容吞掉。
	dump := "CREATE TABLE `shd_email_log` (`id` int, `message` text);\n" +
		"INSERT INTO `shd_email_log` VALUES (1,'x\\';y');\n" +
		"INSERT INTO `shd_email_log` VALUES (2,'\\\"a\\\";b'),(3,'plain');\n" +
		"CREATE TABLE `shd_host` (`id` int, `name` varchar(10));\n" +
		"INSERT INTO `shd_host` VALUES (1,'a'),(2,'b');\n"
	var seen []string
	rows := 0
	st, err := Parse(&oneByteReader{s: dump}, Options{
		OnTable: func(tb *Table) bool { seen = append(seen, tb.Name); return tb.Name != "shd_email_log" },
		OnRow:   func(*Record) error { rows++; return nil },
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(seen) != 2 || seen[1] != "shd_host" {
		t.Fatalf("跳过表之后的表丢了: 看到的表=%v", seen)
	}
	if rows != 2 {
		t.Fatalf("shd_host 应有 2 行, got %d (stats=%+v)", rows, st)
	}
}
