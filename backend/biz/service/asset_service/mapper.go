package asset_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
)

// 资产账户类型（DB 存 varchar，proto 是 int32 account_type）
var assetAccountTypeEnum = map[string]int32{"cash": 1, "credit": 2, "gift": 3, "voucher": 3}

// 资产流水类型：DB 存 varchar type，proto 是 int32 transaction_type
// （注释里的取值为 1充值 2消费 3退款 4调整 5冻结 6解冻）。
// 取值来源见 repo.AssetTxType*，另有 referral_service 直接写入的 'commission'。
var assetTxTypeEnum = map[string]int32{
	"credit":   1,
	"recharge": 1,
	"debit":    2,
	"refund":   3,
	"adjust":   4,
	"freeze":   5,
	"unfreeze": 6,
}

// assetTxTypeCode 把 DB 的 type 字符串映射成 proto 的数字枚举。
//
// 'commission'（推广佣金）不在 proto 枚举里，但结算是入账、冲回是出账，
// 方向就写在同一行的 amount 符号上，据此归入 1/2 比恒返回 0 更贴近事实；
// 返回 0 会让前端把类型列显示成原始的 0，等于没有类型。
func assetTxTypeCode(t *entity.AssetTransaction) int32 {
	if t == nil {
		return 0
	}
	if code, ok := assetTxTypeEnum[t.Type]; ok {
		return code
	}
	if t.Type == "commission" {
		if strings.HasPrefix(strings.TrimSpace(t.Amount), "-") {
			return 2
		}
		return 1
	}
	return 0
}

// fillAssetAccountInfos 回填 utils.ArrCopyPtr 拷不过去的账户字段。
//
// total_recharged→total_recharge、total_consumed→total_consumption 两对名字差一个词尾，
// 泛型拷贝按字段名配对时直接丢弃，实测两列在库里有值而接口恒返回空字符串，
// 前端「资产账户」页的累计充值/累计消费两列因此一直是空的。
func fillAssetAccountInfos(infos []*asset.AssetAccountInfo, src []entity.AssetAccount) {
	if len(infos) != len(src) {
		return
	}
	for i, info := range infos {
		if info == nil {
			continue
		}
		info.AccountType = assetAccountTypeEnum[src[i].Type]
		info.TotalRecharge = src[i].TotalRecharged
		info.TotalConsumption = src[i].TotalConsumed
	}
}

// fillAssetTransactionInfos 回填流水的类型枚举。
//
// entity 的 Type 与 Info 的 TransactionType 名字对不上，泛型拷贝静默丢弃，
// 结果是所有流水行的类型列恒为 0。payment_service 里同因的
// fillTransactionTypes 已经修过一次，这里是同一个坑的另一处。
func fillAssetTransactionInfos(infos []*asset.AssetTransactionInfo, src []entity.AssetTransaction) {
	if len(infos) != len(src) {
		return
	}
	for i, info := range infos {
		if info == nil {
			continue
		}
		info.TransactionType = assetTxTypeCode(&src[i])
	}
}

// enrichAssetAccountIdentities 补齐资产账户列表的租户名。
//
// asset_accounts 只有 tenant_id，管理端「租户资产」页的租户列恒为空。
// AssetAccountInfo 里没有用户名字段，所以只回填 tenant_name。
// 整页只多一次查询，见 repo.EnrichTenantIdentity。
func enrichAssetAccountIdentities(ctx context.Context, infos []*asset.AssetAccountInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *asset.AssetAccountInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *asset.AssetAccountInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
		})
}

// fillAssetTransactionTenant 给流水补 tenant_id。
//
// asset_transactions 只有 account_id，proto 却有 tenant_id 字段，
// 泛型拷贝找不到来源，管理端流水列表里这一列恒为 0。
// 该接口的路径参数就是账户 ID，整页流水同属一个账户，
// 所以查一次账户即可，不需要按行查。
func fillAssetTransactionTenant(infos []*asset.AssetTransactionInfo, account *entity.AssetAccount) {
	if account == nil {
		return
	}
	for _, info := range infos {
		if info == nil {
			continue
		}
		info.TenantId = account.TenantId
	}
}
