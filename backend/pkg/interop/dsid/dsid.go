// Package dsid 派生「下游身份」：魔方两代上游在下单时要求下游报上 downstream_token /
// downstream_host_id，并在回推状态时原样带回。这两个值必须**可重算**（同一实例重试开通
// 得到同一对值，上游才认得出"这单已下过"），所以由接入点密钥 + 实例编号派生，不落库。
//
// 进货插件（plugins/provisioner）与回推接收端（biz/handler/zjmfcompat）共用这一处，
// 两边算法一旦分叉，上游推回来的状态就找不到实例。
package dsid

import (
	"crypto/sha256"
	"encoding/hex"
	"hash/fnv"
)

// Token 下游令牌：sha256(密钥|实例编号) 前 16 字节的十六进制（32 位，与魔方自己 md5 生成的同长）。
func Token(secret, instanceNo string) string {
	sum := sha256.Sum256([]byte(secret + "|" + instanceNo))
	return hex.EncodeToString(sum[:16])
}

// HostID 下游主机 id：fnv32a(实例编号) 落到正 int32（上游列是 int(11)）；0 换成 1。
func HostID(instanceNo string) int64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(instanceNo))
	id := int64(h.Sum32() & 0x7fffffff)
	if id == 0 {
		id = 1
	}
	return id
}
