package admin_role_service

// 商品管理 2.6.0.0 的五个权限点第一次补进库时，按老权限点授给原来就能做这件事的角色（两版都有）：
//   - 已删除列表、恢复、批量删除 ← 「商品-删除」：批量删除就是一次删很多个；能删的人也该能看到删了什么、删错了能恢复
//   - 批量上架 / 下架 ← 「商品-更新」：单个编辑本来就能改状态
//   - 上游来源筛选项 ← 「商品-查看」：只读，商品列表的筛选下拉
//
// 只在第一次补进库时授一次，之后管理员取消勾选不会被勾回去（grantImpliedAuthorities）。
func init() {
	del := []string{"admin:products::delete"}
	impliedAnyOf["admin:products:deleted:get"] = del
	impliedAnyOf["admin:products::restore:post"] = del
	impliedAnyOf["admin:products:batch-delete:post"] = del
	impliedAnyOf["admin:products:batch-status:post"] = []string{"admin:products::put"}
	impliedAnyOf["admin:products:upstream-sources:get"] = []string{"admin:products:get"}
}
