package backup

import "testing"

func TestValidName(t *testing.T) {
	for n, want := range map[string]bool{
		"db-20260903-190000-1.0.2-manual.sql.gz":      true,
		"db-20260903-190000-1.0.2-pre-upgrade.sql.gz": true,
		"db-20260903-190000-dev-manual.sql.gz":        true,
		"../etc/passwd":                               false,
		"db-20260903-190000-1.0.2-manual.sql":         false,
		"db-20260903-190000-1.0.2-manual.sql.gz.oss":  false,
		"x.sql.gz": false,
	} {
		if got := validName(n); got != want {
			t.Errorf("%q: got %v want %v", n, got, want)
		}
		if m := nameRe.FindStringSubmatch(n); want && (m == nil || m[2] == "") {
			t.Errorf("%q: 应能解析出版本", n)
		}
	}
}

func TestLibpqDSN(t *testing.T) {
	cases := map[string]string{
		"postgres://u:p@h:5432/db?timezone=Asia/Shanghai":                 "postgres://u:p@h:5432/db",
		"postgres://u:p@h:5432/db?sslmode=disable&timezone=Asia/Shanghai": "postgres://u:p@h:5432/db?sslmode=disable",
		"postgres://u:p@h:5432/db":                                        "postgres://u:p@h:5432/db",
		"host=h dbname=db":                                                "host=h dbname=db",
	}
	for in, want := range cases {
		if got := libpqDSN(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
