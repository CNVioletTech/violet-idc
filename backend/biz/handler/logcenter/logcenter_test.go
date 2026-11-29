package logcenter

import "testing"

func TestParseLogLine(t *testing.T) {
	l := parseLogLine(`2026/09/02 14:30:29.567444 dispatch.go:166: [Warn] notify: email send failed event=x to=a@b.c: 554 "IP rejected"`)
	if l.Time != "2026/09/02 14:30:29" || l.Source != "dispatch.go:166" || l.Level != "Warn" || l.Msg == "" {
		t.Fatalf("bad parse: %+v", l)
	}
	l = parseLogLine("2026/09/02 14:16:25 [迁移] 已记录迁移: x")
	if l.Level != "" || l.Msg == "" {
		t.Fatalf("non-hlog line should be raw: %+v", l)
	}
}

func TestQueryBuilder(t *testing.T) {
	q := &query{}
	q.eq("a", " x ")
	q.eqInt("b", "0")
	q.eqInt("c", "7")
	q.like("k", "m", "n")
	if q.sql() != "a = $1 AND c = $2 AND (m ILIKE $3 OR n ILIKE $3)" || len(q.args) != 3 {
		t.Fatalf("got %q %v", q.sql(), q.args)
	}
}
