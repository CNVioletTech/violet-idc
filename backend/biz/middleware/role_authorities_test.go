package middleware

import (
	"testing"

	"Printf/backend_template/biz/model/entity"
)

func ptrBool(b bool) *bool { return &b }

// roles.menu 的语义是「已授权集合」。checked 显式为 false 的行是旧版
// UpdateRoleMenus（全表 + 标记）留下的脏数据——一旦把它们算进权限集合，
// 只要运营在角色页保存过一次权限，该角色就拿到了全部权限点。
func TestAuthoritiesOf_SkipsUnchecked(t *testing.T) {
	menu := []entity.MenuInfo{
		{Authority: "admin:orders:get", Checked: ptrBool(true)},
		{Authority: "admin:users::delete:delete", Checked: ptrBool(false)},
		{Authority: "admin:tenants:get", Checked: ptrBool(false)},
	}
	got := authoritiesOf(menu)
	if !got["admin:orders:get"] {
		t.Fatal("勾选的权限点应当在集合内")
	}
	if got["admin:users::delete:delete"] || got["admin:tenants:get"] {
		t.Fatalf("checked=false 的权限点不应被授予: %v", got)
	}
	if len(got) != 1 {
		t.Fatalf("期望 1 个权限点，实际 %d 个: %v", len(got), got)
	}
}

// seed 写的快照没有 checked 字段，语义是「整行存在即已授权」，不能被误伤。
func TestAuthoritiesOf_NilCheckedIsGranted(t *testing.T) {
	menu := []entity.MenuInfo{
		{Authority: "admin:orders:get"},
		{Authority: "admin:payments:get"},
	}
	got := authoritiesOf(menu)
	if len(got) != 2 || !got["admin:orders:get"] || !got["admin:payments:get"] {
		t.Fatalf("缺 checked 字段的老快照应视为已授权: %v", got)
	}
}

// 目录行没有 authority，不该在权限集合里留下空串键。
func TestAuthoritiesOf_IgnoresEmptyAuthority(t *testing.T) {
	menu := []entity.MenuInfo{
		{Title: "系统管理", Checked: ptrBool(true)},
		{Authority: "admin:info:get", Checked: ptrBool(true)},
	}
	got := authoritiesOf(menu)
	if _, ok := got[""]; ok {
		t.Fatal("空 authority 不应进入权限集合")
	}
	if len(got) != 1 {
		t.Fatalf("期望 1 个权限点，实际 %d 个: %v", len(got), got)
	}
}

func TestAuthoritiesOf_EmptySnapshot(t *testing.T) {
	if got := authoritiesOf(nil); len(got) != 0 {
		t.Fatalf("空快照应当零权限，实际: %v", got)
	}
}
