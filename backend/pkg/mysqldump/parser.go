package mysqldump

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Column 一列。
type Column struct {
	Name    string
	Type    string // 原始类型串，如 int(11) unsigned / varchar(255) / decimal(10,2)
	Comment string
}

// Table 一张表的结构。
type Table struct {
	Name    string
	Columns []Column
	index   map[string]int
}

// Col 列下标；不存在返回 -1。
func (t *Table) Col(name string) int {
	if t == nil {
		return -1
	}
	if i, ok := t.index[name]; ok {
		return i
	}
	return -1
}

// Has 是否有该列。
func (t *Table) Has(name string) bool { return t.Col(name) >= 0 }

// Value 一个字段值。Null 为真时 S 无意义。
type Value struct {
	S    string
	Null bool
}

// Record 一行。
type Record struct {
	Table *Table
	Vals  []Value
}

// Get 按列名取值；列不存在或为 NULL 时 ok=false。
func (r *Record) Get(col string) (string, bool) {
	i := r.Table.Col(col)
	if i < 0 || i >= len(r.Vals) || r.Vals[i].Null {
		return "", false
	}
	return r.Vals[i].S, true
}

// Str 按列名取字符串；NULL / 不存在 → ""。
func (r *Record) Str(col string) string {
	s, _ := r.Get(col)
	return s
}

// Int 按列名取整数；非数字 → 0。
func (r *Record) Int(col string) int64 {
	s, ok := r.Get(col)
	if !ok {
		return 0
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
		return int64(f)
	}
	return 0
}

// Float 按列名取浮点；非数字 → 0。
func (r *Record) Float(col string) float64 {
	s, ok := r.Get(col)
	if !ok {
		return 0
	}
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

// IsNull 该列是否为 NULL（不存在也算）。
func (r *Record) IsNull(col string) bool {
	_, ok := r.Get(col)
	return !ok
}

// Map 转成 map[列名]值（NULL → nil）。调试与快照用，热路径别用。
func (r *Record) Map() map[string]any {
	m := make(map[string]any, len(r.Vals))
	for i, c := range r.Table.Columns {
		if i >= len(r.Vals) {
			break
		}
		if r.Vals[i].Null {
			m[c.Name] = nil
		} else {
			m[c.Name] = r.Vals[i].S
		}
	}
	return m
}

// Options 解析回调。
type Options struct {
	// OnTable 每遇到一条 CREATE TABLE 调一次；返回 false 则该表的 INSERT 全部按字节跳过。
	// 为 nil 时所有表都要。
	OnTable func(t *Table) bool
	// OnRow 每行一次；返回错误则解析终止并把错误带出去。
	OnRow func(rec *Record) error
	// OnSkipped 被跳过的表每条 INSERT 语句回调一次（字节数），供进度统计；可为 nil。
	OnSkipped func(table string, bytes int64)
}

// Stats 解析统计。
type Stats struct {
	Tables    int
	Rows      int64
	Bytes     int64
	SkipBytes int64
}

// ErrStop 由 OnRow 返回时表示主动提前结束（不算错误）。
var ErrStop = errors.New("mysqldump: stop")

// Parse 流式解析。
func Parse(r io.Reader, opt Options) (*Stats, error) {
	p := &parser{
		br:     bufio.NewReaderSize(r, 4<<20),
		opt:    opt,
		tables: map[string]*Table{},
		want:   map[string]bool{},
		stats:  &Stats{},
	}
	err := p.run()
	if errors.Is(err, ErrStop) {
		err = nil
	}
	return p.stats, err
}

type parser struct {
	br     *bufio.Reader
	opt    Options
	tables map[string]*Table
	want   map[string]bool
	stats  *Stats
	line   int
	// pendingEscape 块扫描跳过引号串时，反斜杠正好落在块尾，下一块的首字节是被转义的
	pendingEscape bool
}

func (p *parser) readByte() (byte, error) {
	b, err := p.br.ReadByte()
	if err == nil {
		p.stats.Bytes++
		if b == '\n' {
			p.line++
		}
	}
	return b, err
}

func (p *parser) peekByte() (byte, error) {
	b, err := p.br.Peek(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (p *parser) run() error {
	for {
		b, err := p.readByte()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == ';':
			continue
		case b == '-':
			// -- 注释到行尾
			if nb, _ := p.peekByte(); nb == '-' {
				if err := p.skipLine(); err != nil {
					return err
				}
				continue
			}
			if err := p.skipStatement(); err != nil {
				return err
			}
		case b == '#':
			if err := p.skipLine(); err != nil {
				return err
			}
		case b == '/':
			if nb, _ := p.peekByte(); nb == '*' {
				if err := p.skipBlockComment(); err != nil {
					return err
				}
				continue
			}
			if err := p.skipStatement(); err != nil {
				return err
			}
		default:
			// 读语句首词判断类型
			word, err := p.readWord(b)
			if err != nil {
				return err
			}
			switch strings.ToUpper(word) {
			case "CREATE":
				if err := p.parseCreate(); err != nil {
					return err
				}
			case "INSERT", "REPLACE":
				if err := p.parseInsert(); err != nil {
					return err
				}
			default:
				if err := p.skipStatement(); err != nil {
					return err
				}
			}
		}
	}
}

func (p *parser) skipLine() error {
	for {
		chunk, err := p.chunk()
		if len(chunk) == 0 {
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			continue
		}
		if i := bytes.IndexByte(chunk, '\n'); i >= 0 {
			p.discard(i + 1)
			return nil
		}
		p.discard(len(chunk))
	}
}

func (p *parser) skipBlockComment() error {
	// 已读到 '/'，下一字节是 '*'
	if _, err := p.readByte(); err != nil {
		return err
	}
	prev := byte(0)
	for {
		b, err := p.readByte()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if prev == '*' && b == '/' {
			return nil
		}
		prev = b
	}
}

// skipStatement 跳到语句结束的 ';'（引号 / 反引号内的分号不算）。
func (p *parser) skipStatement() error {
	_, err := p.skipUntilSemicolon(nil)
	return err
}

// skipUntilSemicolon 跳过直到语句结束；count 非 nil 时累计字节数。
// 按缓冲块扫描（bytes.IndexAny 找关键字符），跳过几个 GB 的日志表时不逐字节进函数。
func (p *parser) skipUntilSemicolon(count *int64) (int64, error) {
	var n int64
	var quote byte
	for {
		chunk, err := p.chunk()
		if len(chunk) == 0 {
			if err == io.EOF {
				return n, nil
			}
			if err != nil {
				return n, err
			}
			continue
		}
		consumed := 0
		done := false
		for consumed < len(chunk) && !done {
			// 上一块以反斜杠结尾：这一块的首字节是被转义的，无条件吞掉。
			// 这个判断必须在引号分支**之前**——原先只在引号外判，而反斜杠只会
			// 出现在引号内，于是被转义的 \' 被当成了真的闭合引号，之后引号
			// 内外颠倒，整条语句的 ';' 全被当作字符串内容，一路吞到文件末尾。
			if p.pendingEscape {
				p.pendingEscape = false
				consumed++
				continue
			}
			rest := chunk[consumed:]
			if quote != 0 {
				// 引号内：找转义或闭合引号
				var i int
				if quote == '`' {
					i = bytes.IndexByte(rest, '`')
				} else {
					i = bytes.IndexAny(rest, string([]byte{'\\', quote}))
				}
				if i < 0 {
					consumed = len(chunk)
					break
				}
				if rest[i] == '\\' {
					// 转义：跳过反斜杠和它后面的一个字节（可能在下一块，靠 pendingEscape 处理）
					if i+1 < len(rest) {
						consumed += i + 2
					} else {
						consumed += i + 1
						p.pendingEscape = true
					}
					continue
				}
				quote = 0
				consumed += i + 1
				continue
			}
			i := bytes.IndexAny(rest, "'\"`;")
			if i < 0 {
				consumed = len(chunk)
				break
			}
			if rest[i] == ';' {
				consumed += i + 1
				done = true
				break
			}
			quote = rest[i]
			consumed += i + 1
		}
		p.discard(consumed)
		n += int64(consumed)
		if done {
			if count != nil {
				*count += n
			}
			return n, nil
		}
	}
}

// chunk 取当前缓冲区里已有的字节（不消费）；缓冲区空时先填充。
func (p *parser) chunk() ([]byte, error) {
	if p.br.Buffered() == 0 {
		if _, err := p.br.Peek(1); err != nil {
			return nil, err
		}
	}
	return p.br.Peek(p.br.Buffered())
}

// discard 消费 n 字节并维护统计。
func (p *parser) discard(n int) {
	if n <= 0 {
		return
	}
	buf, _ := p.br.Peek(n)
	p.line += bytes.Count(buf, []byte{'\n'})
	_, _ = p.br.Discard(n)
	p.stats.Bytes += int64(n)
}

func (p *parser) readWord(first byte) (string, error) {
	var sb strings.Builder
	sb.WriteByte(first)
	for {
		b, err := p.peekByte()
		if err == io.EOF {
			return sb.String(), nil
		}
		if err != nil {
			return "", err
		}
		if !isIdentByte(b) {
			return sb.String(), nil
		}
		_, _ = p.readByte()
		sb.WriteByte(b)
	}
}

func isIdentByte(b byte) bool {
	return b == '_' || b == '$' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func (p *parser) skipSpaces() error {
	for {
		b, err := p.peekByte()
		if err != nil {
			return err
		}
		if b != ' ' && b != '\t' && b != '\r' && b != '\n' {
			return nil
		}
		_, _ = p.readByte()
	}
}

// readIdent 读一个标识符（可带反引号），并跳过前导空白。
func (p *parser) readIdent() (string, error) {
	if err := p.skipSpaces(); err != nil {
		return "", err
	}
	b, err := p.readByte()
	if err != nil {
		return "", err
	}
	if b == '`' {
		var sb strings.Builder
		for {
			c, err := p.readByte()
			if err != nil {
				return "", err
			}
			if c == '`' {
				if nb, _ := p.peekByte(); nb == '`' { // `` 转义
					_, _ = p.readByte()
					sb.WriteByte('`')
					continue
				}
				return sb.String(), nil
			}
			sb.WriteByte(c)
		}
	}
	if !isIdentByte(b) {
		return "", fmt.Errorf("mysqldump: 第 %d 行：期望标识符，得到 %q", p.line+1, b)
	}
	return p.readWord(b)
}

// parseCreate 已读完 "CREATE"。只处理 CREATE TABLE，其余（VIEW/TRIGGER…）跳过。
func (p *parser) parseCreate() error {
	if err := p.skipSpaces(); err != nil {
		return err
	}
	b, err := p.readByte()
	if err != nil {
		return err
	}
	word, err := p.readWord(b)
	if err != nil {
		return err
	}
	if strings.ToUpper(word) != "TABLE" {
		return p.skipStatement()
	}
	// 可能有 IF NOT EXISTS
	name, err := p.readIdent()
	if err != nil {
		return err
	}
	if strings.EqualFold(name, "IF") {
		for i := 0; i < 2; i++ { // NOT EXISTS
			if _, err := p.readIdent(); err != nil {
				return err
			}
		}
		if name, err = p.readIdent(); err != nil {
			return err
		}
	}
	// db.table 形式
	if nb, _ := p.peekByte(); nb == '.' {
		_, _ = p.readByte()
		if name, err = p.readIdent(); err != nil {
			return err
		}
	}
	// 读到语句结束，拿到完整定义文本再抠列
	body, err := p.readStatementText()
	if err != nil {
		return err
	}
	t := &Table{Name: name, index: map[string]int{}}
	for _, c := range parseColumns(body) {
		t.index[c.Name] = len(t.Columns)
		t.Columns = append(t.Columns, c)
	}
	p.tables[name] = t
	p.stats.Tables++
	want := true
	if p.opt.OnTable != nil {
		want = p.opt.OnTable(t)
	}
	p.want[name] = want
	return nil
}

// readStatementText 读到语句结束（分号），返回文本（不含分号）。只用于 CREATE TABLE 这类小语句。
func (p *parser) readStatementText() (string, error) {
	var sb strings.Builder
	var quote byte
	escaped := false
	for {
		b, err := p.readByte()
		if err == io.EOF {
			return sb.String(), nil
		}
		if err != nil {
			return "", err
		}
		if quote != 0 {
			sb.WriteByte(b)
			if escaped {
				escaped = false
				continue
			}
			switch b {
			case '\\':
				if quote != '`' {
					escaped = true
				}
			case quote:
				quote = 0
			}
			continue
		}
		switch b {
		case '\'', '"', '`':
			quote = b
		case ';':
			return sb.String(), nil
		}
		sb.WriteByte(b)
	}
}

// parseColumns 从 CREATE TABLE 的括号体里抠出列定义：每个以反引号开头的顶层条目。
func parseColumns(body string) []Column {
	start := strings.IndexByte(body, '(')
	if start < 0 {
		return nil
	}
	// 找到与之匹配的右括号
	depth := 0
	end := -1
	var quote byte
	for i := start; i < len(body); i++ {
		c := body[i]
		if quote != 0 {
			if c == '\\' && quote != '`' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		end = len(body)
	}
	inner := body[start+1 : end]
	var cols []Column
	for _, item := range splitTopLevel(inner) {
		item = strings.TrimSpace(item)
		if !strings.HasPrefix(item, "`") {
			continue // PRIMARY KEY / KEY / CONSTRAINT …
		}
		close := strings.IndexByte(item[1:], '`')
		if close < 0 {
			continue
		}
		name := item[1 : 1+close]
		rest := strings.TrimSpace(item[2+close:])
		col := Column{Name: name, Type: firstTypeToken(rest)}
		if i := strings.Index(strings.ToUpper(rest), "COMMENT "); i >= 0 {
			col.Comment = unquoteSQL(strings.TrimSpace(rest[i+8:]))
		}
		cols = append(cols, col)
	}
	return cols
}

// splitTopLevel 按顶层逗号切分（括号 / 引号内的逗号不切）。
func splitTopLevel(s string) []string {
	var out []string
	depth := 0
	var quote byte
	last := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote != '`' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[last:i])
				last = i + 1
			}
		}
	}
	out = append(out, s[last:])
	return out
}

// firstTypeToken 取类型串：类型名 + 可选的 (…) + unsigned/zerofill。
func firstTypeToken(rest string) string {
	i := 0
	for i < len(rest) && rest[i] != ' ' && rest[i] != '(' {
		i++
	}
	typ := rest[:i]
	if i < len(rest) && rest[i] == '(' {
		depth := 0
		j := i
		for ; j < len(rest); j++ {
			if rest[j] == '(' {
				depth++
			} else if rest[j] == ')' {
				depth--
				if depth == 0 {
					j++
					break
				}
			}
		}
		typ = rest[:j]
		rest = rest[j:]
	} else {
		rest = rest[i:]
	}
	up := strings.ToUpper(strings.TrimSpace(rest))
	if strings.HasPrefix(up, "UNSIGNED") {
		typ += " unsigned"
	}
	return strings.ToLower(typ)
}

func unquoteSQL(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') {
		q := s[0]
		var sb strings.Builder
		for i := 1; i < len(s); i++ {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				i++
				sb.WriteByte(unescape(s[i]))
				continue
			}
			if c == q {
				if i+1 < len(s) && s[i+1] == q {
					i++
					sb.WriteByte(q)
					continue
				}
				break
			}
			sb.WriteByte(c)
		}
		return sb.String()
	}
	return s
}

func unescape(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	case '0':
		return 0
	case 'Z':
		return 26
	case 'b':
		return '\b'
	}
	return c
}

// parseInsert 已读完 "INSERT"/"REPLACE"。
func (p *parser) parseInsert() error {
	// [LOW_PRIORITY|DELAYED|IGNORE] INTO name [(cols)] VALUES (...),(...)
	var name string
	for {
		w, err := p.readIdent()
		if err != nil {
			return err
		}
		up := strings.ToUpper(w)
		if up == "INTO" {
			if name, err = p.readIdent(); err != nil {
				return err
			}
			break
		}
		if up != "LOW_PRIORITY" && up != "DELAYED" && up != "IGNORE" {
			name = w // 没写 INTO 的方言
			break
		}
	}
	if nb, _ := p.peekByte(); nb == '.' {
		_, _ = p.readByte()
		var err error
		if name, err = p.readIdent(); err != nil {
			return err
		}
	}
	want, known := p.want[name]
	if !known {
		// 没见过 CREATE TABLE（只导了数据的备份）：问一次
		t := &Table{Name: name, index: map[string]int{}}
		p.tables[name] = t
		p.stats.Tables++
		want = true
		if p.opt.OnTable != nil {
			want = p.opt.OnTable(t)
		}
		p.want[name] = want
	}
	if !want {
		n, err := p.skipUntilSemicolon(nil)
		p.stats.SkipBytes += n
		if p.opt.OnSkipped != nil {
			p.opt.OnSkipped(name, n)
		}
		return err
	}
	t := p.tables[name]
	if err := p.skipSpaces(); err != nil {
		return err
	}
	// 可选列清单
	var colMap []int // 值位置 → 表列下标
	if nb, _ := p.peekByte(); nb == '(' {
		_, _ = p.readByte()
		names, err := p.readIdentList()
		if err != nil {
			return err
		}
		if len(t.Columns) == 0 {
			// 无 CREATE TABLE：以 INSERT 的列清单当表结构
			for _, n := range names {
				t.index[n] = len(t.Columns)
				t.Columns = append(t.Columns, Column{Name: n})
			}
		}
		colMap = make([]int, len(names))
		for i, n := range names {
			colMap[i] = t.Col(n)
			if colMap[i] < 0 {
				// CREATE TABLE 里没有的列：追加，保持能读
				t.index[n] = len(t.Columns)
				t.Columns = append(t.Columns, Column{Name: n})
				colMap[i] = len(t.Columns) - 1
			}
		}
	}
	// VALUES 关键字
	w, err := p.readIdent()
	if err != nil {
		return err
	}
	if up := strings.ToUpper(w); up != "VALUES" && up != "VALUE" {
		// INSERT ... SELECT / SET 之类：跳过
		return p.skipStatement()
	}
	// 逐元组
	for {
		if err := p.skipSpaces(); err != nil {
			return err
		}
		b, err := p.readByte()
		if err != nil {
			return err
		}
		if b == ';' {
			return nil
		}
		if b == ',' {
			continue
		}
		if b != '(' {
			return fmt.Errorf("mysqldump: 第 %d 行：表 %s 的 VALUES 里遇到意外字符 %q", p.line+1, name, b)
		}
		vals, err := p.readTuple()
		if err != nil {
			return fmt.Errorf("mysqldump: 第 %d 行：表 %s：%w", p.line+1, name, err)
		}
		rec := &Record{Table: t}
		if colMap != nil {
			rec.Vals = make([]Value, len(t.Columns))
			for i := range rec.Vals {
				rec.Vals[i].Null = true
			}
			for i, v := range vals {
				if i < len(colMap) {
					rec.Vals[colMap[i]] = v
				}
			}
		} else {
			rec.Vals = vals
			if len(t.Columns) == 0 {
				// 既没 CREATE TABLE 也没列清单：按位置起名 c0..cn
				for i := range vals {
					n := "c" + strconv.Itoa(i)
					t.index[n] = i
					t.Columns = append(t.Columns, Column{Name: n})
				}
			}
		}
		p.stats.Rows++
		if p.opt.OnRow != nil {
			if err := p.opt.OnRow(rec); err != nil {
				return err
			}
		}
	}
}

// readIdentList 已读掉 '('，读 `a`,`b`,`c`) 形式的列清单。
func (p *parser) readIdentList() ([]string, error) {
	var out []string
	for {
		n, err := p.readIdent()
		if err != nil {
			return nil, err
		}
		out = append(out, n)
		if err := p.skipSpaces(); err != nil {
			return nil, err
		}
		b, err := p.readByte()
		if err != nil {
			return nil, err
		}
		if b == ')' {
			return out, nil
		}
		if b != ',' {
			return nil, fmt.Errorf("mysqldump: 列清单里遇到 %q", b)
		}
	}
}

// readTuple 已读掉 '('，读到与之匹配的 ')'。
func (p *parser) readTuple() ([]Value, error) {
	var vals []Value
	var buf bytes.Buffer
	for {
		if err := p.skipSpaces(); err != nil {
			return nil, err
		}
		b, err := p.readByte()
		if err != nil {
			return nil, err
		}
		switch {
		case b == '\'' || b == '"':
			buf.Reset()
			if err := p.readQuoted(b, &buf); err != nil {
				return nil, err
			}
			vals = append(vals, Value{S: buf.String()})
		case b == ')':
			// 空元组 "()" 不会出现；这里是值之间多余的 ')'
			return vals, nil
		default:
			// 裸 token：NULL / 数字 / 0x.. / _binary '..' / 函数调用（少见）
			buf.Reset()
			buf.WriteByte(b)
			depth := 0
			for {
				nb, err := p.peekByte()
				if err != nil {
					return nil, err
				}
				if depth == 0 && (nb == ',' || nb == ')') {
					break
				}
				_, _ = p.readByte()
				if nb == '(' {
					depth++
				} else if nb == ')' {
					depth--
				}
				buf.WriteByte(nb)
			}
			tok := strings.TrimSpace(buf.String())
			up := strings.ToUpper(tok)
			switch {
			case up == "NULL":
				vals = append(vals, Value{Null: true})
			case strings.HasPrefix(up, "_BINARY"):
				// _binary 'xxx'：引号部分已经被上面当裸 token 吃进来了，去掉前缀再解引号
				rest := strings.TrimSpace(tok[len("_binary"):])
				vals = append(vals, Value{S: unquoteSQL(rest)})
			case strings.HasPrefix(up, "0X") && len(tok) > 2:
				if raw, err := decodeHex(tok[2:]); err == nil {
					vals = append(vals, Value{S: raw})
				} else {
					vals = append(vals, Value{S: tok})
				}
			default:
				vals = append(vals, Value{S: tok})
			}
		}
		// 值后面：',' 继续，')' 结束
		if err := p.skipSpaces(); err != nil {
			return nil, err
		}
		b, err = p.readByte()
		if err != nil {
			return nil, err
		}
		if b == ')' {
			return vals, nil
		}
		if b != ',' {
			return nil, fmt.Errorf("值之间遇到意外字符 %q", b)
		}
	}
}

// readQuoted 已读掉开引号；处理反斜杠转义与双写引号。
// 按缓冲块扫描：普通字符整段拷贝，只在转义 / 引号处逐字节处理。
func (p *parser) readQuoted(q byte, buf *bytes.Buffer) error {
	special := string([]byte{'\\', q})
	for {
		chunk, err := p.chunk()
		if len(chunk) == 0 {
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			if err != nil {
				return err
			}
			continue
		}
		i := bytes.IndexAny(chunk, special)
		if i < 0 {
			buf.Write(chunk)
			p.discard(len(chunk))
			continue
		}
		buf.Write(chunk[:i])
		p.discard(i)
		// 现在缓冲区首字节是 '\\' 或 q；用逐字节接口处理它（可能需要跨块看下一个字节）
		b, err := p.readByte()
		if err != nil {
			return err
		}
		if b == '\\' {
			nb, err := p.readByte()
			if err != nil {
				return err
			}
			buf.WriteByte(unescape(nb))
			continue
		}
		// b == q
		nb, err := p.peekByte()
		if err == nil && nb == q {
			_, _ = p.readByte()
			buf.WriteByte(q)
			continue
		}
		return nil
	}
}

func decodeHex(s string) (string, error) {
	if len(s)%2 != 0 {
		return "", errors.New("odd hex")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(out); i++ {
		v, err := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
		if err != nil {
			return "", err
		}
		out[i] = byte(v)
	}
	return string(out), nil
}
