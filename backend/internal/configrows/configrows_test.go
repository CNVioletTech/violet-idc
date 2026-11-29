package configrows

import (
	"testing"
	"unicode/utf8"
)

// 列宽：config.description varchar(64)、title varchar(32)、config_group varchar(32)。
// 超长的行 INSERT 会报 value too long，那一行就永远进不了表——运营看不到这个开关，
// 只能来问（d1c118a 就是这么来的）。这里把列宽钉成测试。
func TestRowsFitColumnWidths(t *testing.T) {
	for _, r := range Rows {
		if n := utf8.RuneCountInString(r.Desc); n > 64 {
			t.Errorf("%s: description %d 字 > 64", r.Key, n)
		}
		if n := utf8.RuneCountInString(r.Title); n > 32 {
			t.Errorf("%s: title %d 字 > 32", r.Key, n)
		}
		if n := utf8.RuneCountInString(r.Group); n > 32 {
			t.Errorf("%s: config_group %d 字 > 32", r.Key, n)
		}
	}
}
