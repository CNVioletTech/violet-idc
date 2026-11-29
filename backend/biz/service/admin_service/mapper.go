package admin_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/model/repo"
)

const adminTimeLayout = "2006-01-02 15:04:05"

// fillAdminInfo 回填 utils.Copy 拷不过去的管理员字段，并抹掉口令散列。
//
// id→user_id、created_at→create_time、updated_at→update_time 三对名字都不同，
// 泛型拷贝按字段名配对填不上：实测 GET /admin/admins 返回 userId=0、createTime=""，
// 而库里是 id=8、created_at=2026-07-21。登录接口另有一份手写映射所以是对的，
// 列表/详情走泛型拷贝就丢了。
//
// Password 则是反过来的问题：entity 和 DTO 同名同类型，于是 bcrypt 散列被原样
// 拷进列表响应。登录接口返回的 password 一直是空串，前端不依赖它，这里对齐成空串。
func fillAdminInfo(info *admin.AdminInfo, row *entity.Admin) {
	if info == nil || row == nil {
		return
	}
	info.UserId = row.Id
	info.CreateTime = row.CreatedAt.ToTime().Format(adminTimeLayout)
	if t := row.UpdatedAt.ToTime(); !t.IsZero() {
		info.UpdateTime = t.Format(adminTimeLayout)
	}
	// sex 是原始码值（"1"/"2"），sex_name 是它的中文名，只是同一列的两种表述。
	// /admin/info 早就这么算了（getSexName），列表/详情漏了，同一个 DTO
	// 在两个接口上不一致
	info.SexName = getSexName(string(row.Sex))
	info.Password = ""
}

// enrichAdminOrgNames 按 organization_id 补组织名。
//
// admins 表只存 organization_id，名称在 organizations 上，泛型拷贝拿不到关联表：
// 管理员列表/详情的 organizationName 恒为空，只有 organizationId 这个裸数字。
// /admin/info 已经这么查过一次（见 GetAdminInfo），这里补上另外两个接口。
//
// 走 repo.FindOrganizationNames 一次批量取回，整页只多一条 SQL。
// 不用「按 organization_id 缓存 + 逐个 FindByID」：缓存只在同页多人同组织时才命中，
// 而管理员列表恰恰按组织分散 —— 实测 31 行 / 30 个不同组织时那种写法要发 30 条 SQL，
// limit 上限 200 时就是 200 条。这与 fapiao 列表被改掉的是同一个退化模式。
func (s *AdminService) enrichAdminOrgNames(ctx context.Context, infos []*admin.AdminInfo, rows []entity.Admin) {
	if len(infos) != len(rows) {
		return
	}
	orgIds := make([]int64, 0, len(rows))
	for i := range rows {
		orgIds = append(orgIds, int64(rows[i].OrganizationId))
	}
	names := repo.FindOrganizationNames(ctx, orgIds)
	if len(names) == 0 {
		return
	}
	for i, info := range infos {
		if info == nil {
			continue
		}
		// 查不到的组织（已硬删）保持空串，不让一行影响整页
		if name, ok := names[int64(rows[i].OrganizationId)]; ok {
			info.OrganizationName = name
		}
	}
}

func fillAdminInfos(infos []*admin.AdminInfo, rows []entity.Admin) {
	if len(infos) != len(rows) {
		return
	}
	for i, info := range infos {
		fillAdminInfo(info, &rows[i])
	}
}
