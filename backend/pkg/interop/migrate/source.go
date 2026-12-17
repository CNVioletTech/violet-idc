package migrate

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"Printf/backend_template/pkg/mysqldump"
)

// Source 一个来源系统的读取器：声明要哪些表，收完行后组装 Dataset。
type Source interface {
	System() System
	// Tables 需要读取的表名集合（其余表按字节跳过）。
	Tables() map[string]bool
	// Build 用收集到的行组装 Dataset。rows[表名] 为该表全部行。
	Build(tables map[string]*mysqldump.Table, rows map[string][]*mysqldump.Record) (*Dataset, error)
}

var sources = map[System]func() Source{}

// RegisterSource 注册来源实现（各 source_*.go 的 init）。
func RegisterSource(sys System, ctor func() Source) { sources[sys] = ctor }

// NewSource 按系统标识取读取器。
func NewSource(sys System) (Source, error) {
	ctor, ok := sources[sys]
	if !ok {
		return nil, fmt.Errorf("migrate: 不支持的来源系统 %q", sys)
	}
	return ctor(), nil
}

// Systems 已注册的来源。
func Systems() []System {
	out := make([]System, 0, len(sources))
	for s := range sources {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Detect 按备份里的表名猜来源系统："" 表示认不出。
func Detect(tableNames []string) System {
	has := map[string]bool{}
	for _, n := range tableNames {
		has[n] = true
	}
	switch {
	case has["idcsmart_client"] && has["idcsmart_host"]:
		return SystemZJMF10
	case has["shd_clients"] && has["shd_host"]:
		return SystemMofang3
	}
	return ""
}

// Probe 备份探测结果（第一遍只读表结构与行数，不组装对象）。
type Probe struct {
	System     System
	Tables     []ProbeTable
	Bytes      int64
	SkipBytes  int64
	TotalRows  int64
	SkipTables []string
}

// ProbeTable 一张表的探测信息。
type ProbeTable struct {
	Name    string
	Columns int
	Rows    int64
	Skipped bool
	Bytes   int64
}

// LogTable 日志类表：探测与加载都按字节跳过（动辄几个 GB，且没有迁移价值）。
func LogTable(name string) bool {
	for _, s := range []string{"_log", "run_croning", "run_maping", "_cache", "email_log", "sms_log", "system_message"} {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}

// ProbeDump 扫一遍备份：表清单、行数、系统识别。
func ProbeDump(r io.Reader) (*Probe, error) {
	p := &Probe{}
	counts := map[string]*ProbeTable{}
	order := []string{}
	st, err := mysqldump.Parse(r, mysqldump.Options{
		OnTable: func(t *mysqldump.Table) bool {
			pt := &ProbeTable{Name: t.Name, Columns: len(t.Columns), Skipped: LogTable(t.Name)}
			counts[t.Name] = pt
			order = append(order, t.Name)
			return !pt.Skipped
		},
		OnRow: func(rec *mysqldump.Record) error {
			counts[rec.Table.Name].Rows++
			return nil
		},
		OnSkipped: func(table string, n int64) {
			if pt, ok := counts[table]; ok {
				pt.Bytes += n
			}
		},
	})
	if err != nil {
		return nil, err
	}
	for _, n := range order {
		pt := counts[n]
		p.Tables = append(p.Tables, *pt)
		if pt.Skipped {
			p.SkipTables = append(p.SkipTables, n)
		}
	}
	p.Bytes, p.SkipBytes, p.TotalRows = st.Bytes, st.SkipBytes, st.Rows
	p.System = Detect(order)
	return p, nil
}

// Load 第二遍：按来源读取器要的表收集行并组装 Dataset。
func Load(r io.Reader, src Source) (*Dataset, error) {
	want := src.Tables()
	tables := map[string]*mysqldump.Table{}
	rows := map[string][]*mysqldump.Record{}
	_, err := mysqldump.Parse(r, mysqldump.Options{
		OnTable: func(t *mysqldump.Table) bool {
			tables[t.Name] = t
			return want[t.Name]
		},
		OnRow: func(rec *mysqldump.Record) error {
			rows[rec.Table.Name] = append(rows[rec.Table.Name], rec)
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	ds, err := src.Build(tables, rows)
	if err != nil {
		return nil, err
	}
	ds.System = src.System()
	return ds, nil
}

// LoadFile 打开备份文件并 Load。
func LoadFile(path string, src Source) (*Dataset, error) {
	rc, err := mysqldump.Open(path)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return Load(rc, src)
}

// Ext 是否是支持的备份文件扩展名。
func Ext(path string) bool { return mysqldump.Ext(path) }

// ProbeFile 打开备份文件并 ProbeDump。
func ProbeFile(path string) (*Probe, error) {
	rc, err := mysqldump.Open(path)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return ProbeDump(rc)
}
