package migrate

// TableMeta represents table metadata extracted from proto definitions
type TableMeta struct {
	Name        string
	Schema      string
	Comment     string
	Columns     []ColumnMeta
	Indexes     []IndexMeta
	ForeignKeys []ForeignKeyMeta
	Checks      []CheckMeta
	PrimaryKeys []string // Composite primary key columns
	Exclude     string   // Exclusion constraint
	PartitionBy string   // Partition clause
	IsView      bool     // Whether this is a view
	View        *ViewMeta
	IsVirtual   bool // Virtual table (skip DDL generation)
}

// ColumnMeta represents column metadata
type ColumnMeta struct {
	Name      string
	Type      string
	Comment   string
	NotNull   bool
	IsPK      bool
	IsAuto    bool
	Unique    bool
	Default   string
	IsArray   bool
	ArrayDim  int
	Reference string // Simple foreign key reference "table(column)"
}

// IndexMeta represents index metadata
type IndexMeta struct {
	Name       string
	Columns    []string
	Unique     bool
	Method     string
	Where      string
	Comment    string
	Concurrent bool              // CREATE INDEX CONCURRENTLY
	OpClasses  map[string]string // Column operator classes
	Include    []string          // INCLUDE columns for covering indexes
}

// ForeignKeyMeta represents foreign key constraint metadata
type ForeignKeyMeta struct {
	Column        string
	ForeignTable  string
	ForeignColumn string
	OnDelete      string
	OnUpdate      string
}

// CheckMeta represents check constraint metadata
type CheckMeta struct {
	Name string
	Expr string
}

// ViewMeta represents view metadata
type ViewMeta struct {
	Name            string
	Type            ViewType
	SelectSQL       string
	WithData        bool   // For materialized views
	Tablespace      string // For materialized views
	CheckOption     ViewCheckOption
	SecurityBarrier bool
	Dependencies    []string
}

// ViewType represents the type of view
type ViewType int

const (
	ViewDefault ViewType = iota
	ViewMaterialized
	ViewRecursive
)

// ViewCheckOption represents the check option for updatable views
type ViewCheckOption int

const (
	CheckNone ViewCheckOption = iota
	CheckLocal
	CheckCascaded
)

// EnumMeta represents database enum type metadata
type EnumMeta struct {
	Name   string
	Values []EnumValue
}

// EnumValue represents an enum value mapping
type EnumValue struct {
	Name    string
	DBValue string
}

// Entity is an interface that entities must implement to provide metadata
type Entity interface {
	TableMeta() *TableMeta
}
