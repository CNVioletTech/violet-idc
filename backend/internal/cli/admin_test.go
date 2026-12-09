package cli

import "testing"

// 手册写的是 `./smart admin reset-password --user 用户名`：--user 写在子命令后面也要认，
// 不然会悄悄重置 admin 的密码（2.5.0.5 在真包上跑出来的）。
func TestParseAdminArgs(t *testing.T) {
	cases := []struct {
		args []string
		user string
		ok   bool
	}{
		{[]string{"reset-password"}, "", true},
		{[]string{"reset-password", "--user", "张三"}, "张三", true},
		{[]string{"reset-password", "-user=张三"}, "张三", true},
		{[]string{"--user", "张三", "reset-password"}, "张三", true},
		{[]string{"--user=ops", "reset-password", "--user", "张三"}, "张三", true}, // 后写的为准
		{nil, "", false},
		{[]string{"reset"}, "", false},
		{[]string{"reset-password", "张三"}, "", false},            // 忘了写 --user：不猜，报用法
		{[]string{"reset-password", "--user"}, "", false},        // --user 没给值
		{[]string{"reset-password", "--nosuch", "x"}, "", false}, // 认不出的选项
	}
	for _, c := range cases {
		user, ok := ParseAdminArgs(c.args)
		if user != c.user || ok != c.ok {
			t.Errorf("ParseAdminArgs(%q) = (%q, %v)，想要 (%q, %v)", c.args, user, ok, c.user, c.ok)
		}
	}
}
