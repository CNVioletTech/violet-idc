package zjmfcompat

// 进货侧的回推接收端：本站作为**下游**时，上游魔方（v10 / 老财务）在开通、暂停、续费、
// 退订后会往我们配的 downstream_url 推一条状态。两代协议：
//
//	v10     POST {downstream_url}/console/v1/upstream/sync   form: host_id(=我们报的 downstream_host_id), data(RSA 密文)
//	老财务  POST {downstream_url}/api/host/sync              form: id(=downstream_id), token, rand_str, sign(md5)…
//
// 我们不解密、不信任报文内容——只把它当"这台机器变了"的信号：按 downstream_host_id
// 找到实例，立刻用自己的上游凭据拉一次主机信息（SyncHost）。这样既不需要向运营要
// RSA 私钥，也不会被伪造报文改状态；伪造者最多让我们多拉一次上游，且有 10 秒去重。
//
// 接入点配置 downstream_url 填 https://本站域名/zjmf/downstream（nginx 的 /zjmf/ 已转发到后端）。
// 老财务的报文带 token（sha256(密钥|实例编号)），能验就验；v10 的报文没有可验字段。

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/dsid"

	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

const (
	downstreamDedupe = 10 * time.Second
	downstreamFetch  = 15 * time.Second
)

var (
	dsMu   sync.Mutex
	dsSeen = map[int64]time.Time{} // 实例 id → 上次处理时间
)

// DownstreamSyncV10 POST /zjmf/downstream/console/v1/upstream/sync
func DownstreamSyncV10(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	hostID := num(f, "host_id")
	if hostID <= 0 {
		fail(c, "host_id required")
		return
	}
	n := downstreamTrigger(ctx, hostID, "zjmf", "")
	okMsg(c, "ok", map[string]any{"synced": n})
}

// DownstreamSyncFinance POST /zjmf/downstream/api/host/sync
func DownstreamSyncFinance(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	hostID := num(f, "id")
	if hostID <= 0 {
		hostID = num(f, "downstream_id")
	}
	if hostID <= 0 {
		fail(c, "id required")
		return
	}
	n := downstreamTrigger(ctx, hostID, "mofang_finance", str(f, "token"))
	okMsg(c, "ok", map[string]any{"synced": n})
}

// downstreamTrigger 按下游主机 id 找到实例并拉一次主机信息；返回触发了几台。
// token 非空时（老财务）要与 sha256(接入点密钥|实例编号) 一致，不一致的忽略。
func downstreamTrigger(ctx context.Context, hostID int64, provisioner, token string) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT h.service_instance_id, h.endpoint_id, COALESCE(si.identifier::text, '')
		  FROM service_instance_hosts h
		  JOIN service_instances si ON si.id = h.service_instance_id AND si.deleted_at IS NULL
		 WHERE h.provisioner = $1 AND h.raw->>'downstream_host_id' = $2
		 LIMIT 20`, provisioner, strconv.FormatInt(hostID, 10))
	if err != nil {
		hlog.CtxWarnf(ctx, "zjmf downstream: query host_id=%d: %v", hostID, err)
		return 0
	}
	type hit struct {
		siID, endpointID int64
		instanceNo       string
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if rows.Scan(&h.siID, &h.endpointID, &h.instanceNo) == nil {
			hits = append(hits, h)
		}
	}
	rows.Close()
	n := 0
	for _, h := range hits {
		if token != "" && !downstreamTokenOK(ctx, h.endpointID, provisioner, h.instanceNo, token) {
			hlog.CtxWarnf(ctx, "zjmf downstream: token mismatch for instance %d (host_id=%d)", h.siID, hostID)
			continue
		}
		dsMu.Lock()
		last, seen := dsSeen[h.siID]
		if seen && time.Since(last) < downstreamDedupe {
			dsMu.Unlock()
			continue
		}
		dsSeen[h.siID] = time.Now()
		for id, t := range dsSeen { // 顺手清过期项
			if time.Since(t) > time.Hour {
				delete(dsSeen, id)
			}
		}
		dsMu.Unlock()
		n++
		siID := h.siID
		go func() {
			bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), downstreamFetch)
			defer cancel()
			si := loadInstance(bg, siID)
			if si == nil {
				return
			}
			if err := service_instance_service.SyncHost(bg, si); err != nil {
				hlog.CtxWarnf(bg, "zjmf downstream: sync instance %d after upstream push: %v", siID, err)
				return
			}
			hlog.CtxInfof(bg, "zjmf downstream: instance %d refreshed after upstream push (host_id=%d)", siID, hostID)
		}()
	}
	return n
}

// downstreamTokenOK 老财务回推带的 token 是否是我们当初报给上游的那个。
func downstreamTokenOK(ctx context.Context, endpointID int64, provisioner, instanceNo, token string) bool {
	secret := endpointSecret(ctx, endpointID, provisioner)
	if secret == "" || instanceNo == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(token), dsid.Token(secret, instanceNo))
}

// endpointSecret 接入点配置里派生下游令牌用的密钥（老财务 api_password / v10 api_token）。
func endpointSecret(ctx context.Context, endpointID int64, provisioner string) string {
	var raw []byte
	if endpointID > 0 {
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT config FROM provisioner_endpoints WHERE id = $1`, endpointID).Scan(&raw); err != nil {
			return ""
		}
	} else if globals.PluginManager != nil {
		cfg := globals.PluginManager.Config(provisioner)
		return firstNonEmpty(cfg["api_password"], cfg["api_token"])
	}
	cfg := map[string]string{}
	_ = sonic.Unmarshal(raw, &cfg)
	return firstNonEmpty(cfg["api_password"], cfg["api_token"])
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func loadInstance(ctx context.Context, id int64) *entity.ServiceInstance {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM service_instances WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return nil
	}
	si, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.ServiceInstance])
	if err != nil {
		return nil
	}
	return &si
}
