package service_instance_service

// 地域国旗（2.6.1 #110 A11）：客户端实例详情 / 列表带 region_country_code（ISO 3166-1 两位大写字母）。
//
// 来源是地域已有的「国家」字段（resource_domains.country，后台「地域 → 国家 / 城市」那一格）。
// 没另加 country_code 列：resource_domains 有旧代码 RETURNING * 严格按列名读，加列回滚不安全；
// 这一格本来就是管理端可填的国家。填两位字母直接用；填常见中英文国名按下表换；认不出给空串（前端不画国旗）。

import (
	"context"
	"strings"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// countryNameCodes 常见国家 / 地区名 → ISO 两位代码（键已小写、去空格）。
var countryNameCodes = map[string]string{
	"中国": "CN", "中国大陆": "CN", "大陆": "CN", "china": "CN", "mainlandchina": "CN", "prc": "CN",
	"香港": "HK", "中国香港": "HK", "hongkong": "HK", "hk": "HK",
	"澳门": "MO", "中国澳门": "MO", "macau": "MO", "macao": "MO",
	"台湾": "TW", "中国台湾": "TW", "taiwan": "TW",
	"美国": "US", "unitedstates": "US", "usa": "US", "america": "US",
	"日本": "JP", "japan": "JP",
	"韩国": "KR", "southkorea": "KR", "korea": "KR",
	"新加坡": "SG", "singapore": "SG",
	"英国": "GB", "unitedkingdom": "GB", "uk": "GB", "britain": "GB",
	"德国": "DE", "germany": "DE",
	"法国": "FR", "france": "FR",
	"荷兰": "NL", "netherlands": "NL",
	"俄罗斯": "RU", "russia": "RU",
	"加拿大": "CA", "canada": "CA",
	"澳大利亚": "AU", "澳洲": "AU", "australia": "AU",
	"印度": "IN", "india": "IN",
	"越南": "VN", "vietnam": "VN",
	"泰国": "TH", "thailand": "TH",
	"马来西亚": "MY", "malaysia": "MY",
	"印度尼西亚": "ID", "印尼": "ID", "indonesia": "ID",
	"菲律宾": "PH", "philippines": "PH",
	"土耳其": "TR", "turkey": "TR", "türkiye": "TR",
	"巴西": "BR", "brazil": "BR",
	"阿联酋": "AE", "阿拉伯联合酋长国": "AE", "uae": "AE", "unitedarabemirates": "AE",
	"意大利": "IT", "italy": "IT",
	"西班牙": "ES", "spain": "ES",
	"瑞典": "SE", "sweden": "SE",
	"瑞士": "CH", "switzerland": "CH",
	"芬兰": "FI", "finland": "FI",
	"波兰": "PL", "poland": "PL",
	"爱尔兰": "IE", "ireland": "IE",
	"南非": "ZA", "southafrica": "ZA",
	"墨西哥": "MX", "mexico": "MX",
	"阿根廷": "AR", "argentina": "AR",
	"智利": "CL", "chile": "CL",
	"柬埔寨": "KH", "cambodia": "KH",
	"蒙古": "MN", "mongolia": "MN",
	"哈萨克斯坦": "KZ", "kazakhstan": "KZ",
	"以色列": "IL", "israel": "IL",
	"沙特阿拉伯": "SA", "沙特": "SA", "saudiarabia": "SA",
	"巴基斯坦": "PK", "pakistan": "PK",
	"孟加拉": "BD", "孟加拉国": "BD", "bangladesh": "BD",
	"新西兰": "NZ", "newzealand": "NZ",
}

// CountryCodeOf 地域「国家」→ ISO 3166-1 两位大写字母；认不出返回空串。
func CountryCodeOf(country string) string {
	s := strings.TrimSpace(country)
	if s == "" {
		return ""
	}
	if len(s) == 2 && isASCIILetter(s[0]) && isASCIILetter(s[1]) {
		return strings.ToUpper(s)
	}
	key := strings.ToLower(strings.Join(strings.Fields(strings.NewReplacer(".", "", "-", "", "_", "").Replace(s)), ""))
	return countryNameCodes[key]
}

func isASCIILetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

// regionCountryCodes 地域 id → 国家代码（整页一次查询；认不出的不在结果里）。
func regionCountryCodes(ctx context.Context, regionIDs []int64) map[int64]string {
	out := map[int64]string{}
	if len(regionIDs) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT id, COALESCE(country, '') FROM resource_domains WHERE id = ANY($1) AND deleted_at IS NULL`, regionIDs)
	if err != nil {
		hlog.CtxWarnf(ctx, "region country: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var country string
		if rows.Scan(&id, &country) == nil {
			if c := CountryCodeOf(country); c != "" {
				out[id] = c
			}
		}
	}
	return out
}
