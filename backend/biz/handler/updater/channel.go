package updater

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 更新通道可以在后台切换，不必改配置文件重启。
//
// 值存在 config 表（key update.channel），空 = 用配置文件里的 APP_UPDATE_CHANNEL。
// 存库而不是改配置文件：程序不该去改自己的配置文件（容器部署里根本没有那个文件），
// 而且切通道是运营动作，应该和其它后台设置一样随库备份、随库恢复。
const channelKey = "update.channel"

// 通道只有这两个；别的值一律拒绝，否则更新服务器那边会按未知通道查不到任何发布。
var validChannels = map[string]string{"stable": "稳定版", "beta": "开发版"}

var (
	chanMu       sync.RWMutex
	chanCached   string
	chanCachedAt time.Time
)

// currentChannel 当前生效的通道：库里设过就用库里的，否则用配置文件的。
func currentChannel(ctx context.Context) string {
	chanMu.RLock()
	if chanCached != "" && time.Since(chanCachedAt) < time.Minute {
		v := chanCached
		chanMu.RUnlock()
		return v
	}
	chanMu.RUnlock()

	v := ""
	if globals.DB != nil && globals.DB.Pool != nil {
		_ = globals.DB.Pool.QueryRow(ctx,
			`SELECT COALESCE(value,'') FROM config WHERE key = $1 AND deleted_at IS NULL`, channelKey).Scan(&v)
	}
	v = strings.ToLower(strings.TrimSpace(v))
	if _, ok := validChannels[v]; !ok {
		v = ""
		if globals.Cfg != nil {
			v = strings.ToLower(strings.TrimSpace(globals.Cfg.Update.Channel))
		}
		if _, ok := validChannels[v]; !ok {
			v = "stable"
		}
	}
	chanMu.Lock()
	chanCached, chanCachedAt = v, time.Now()
	chanMu.Unlock()
	return v
}

// SetChannel PUT /v1/admin/update/channel  body: {"channel":"stable"|"beta"}
func SetChannel(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Channel string `json:"channel"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	ch := strings.ToLower(strings.TrimSpace(b.Channel))
	if _, ok := validChannels[ch]; !ok {
		utils.BadRequest(ctx, c, errors.New("通道只能是 stable（稳定版）或 beta（开发版）"))
		return
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.BadRequest(ctx, c, errors.New("数据库未就绪"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, title, description, user_visible, config_group, type, created_at, updated_at)
		VALUES ($1, $2, '在线更新通道', 'stable=稳定版 beta=开发版；空则用配置文件的 APP_UPDATE_CHANNEL', false, 'system', 'string', NOW(), NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
		channelKey, ch); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	chanMu.Lock()
	chanCached, chanCachedAt = ch, time.Now()
	chanMu.Unlock()
	// 角标缓存里存着上一个通道的结果，切完通道要立刻按新通道重查
	badgeMu.Lock()
	badgeCache = badgeInfo{}
	badgeMu.Unlock()
	hlog.CtxInfof(ctx, "[UPDATE] 更新通道切换为 %s", ch)
	utils.Ok(ctx, c, code.Success, map[string]any{"channel": ch, "label": validChannels[ch]})
}
