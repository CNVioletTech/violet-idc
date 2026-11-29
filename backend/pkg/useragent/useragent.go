// Package useragent 提供轻量级 User-Agent 解析，仅覆盖登录审计所需的常见场景。
//
// 设计取舍：
//   - 不引入第三方依赖（项目约定尽量不新增依赖），只做字符串特征匹配；
//   - 不追求完备性，识别不出来一律返回空字符串（对应列本身可空），
//     绝不返回 "Unknown" 之类的占位值污染数据；
//   - 匹配顺序很关键：Edge / Opera 的 UA 里同样带 "Chrome"，
//     必须先判 Edg / OPR 再判 Chrome，否则会被统统识别成 Chrome。
package useragent

import "strings"

// 浏览器名称
const (
	BrowserEdge    = "Edge"
	BrowserOpera   = "Opera"
	BrowserFirefox = "Firefox"
	BrowserChrome  = "Chrome"
	BrowserSafari  = "Safari"
)

// 操作系统名称
const (
	OSWindows = "Windows"
	OSMacOS   = "macOS"
	OSIOS     = "iOS"
	OSAndroid = "Android"
	OSLinux   = "Linux"
)

// 设备类型
const (
	DeviceMobile  = "Mobile"
	DeviceTablet  = "Tablet"
	DeviceDesktop = "Desktop"
)

// Parse 解析 User-Agent，返回操作系统、浏览器、设备类型。
// 任何一项无法识别时返回该项的空字符串。
func Parse(ua string) (os, browser, device string) {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return "", "", ""
	}

	os = parseOS(ua)
	browser = parseBrowser(ua)
	device = parseDevice(ua, os)
	return os, browser, device
}

// parseOS 识别操作系统。
// 注意 Android 的 UA 里同样含 "Linux"，必须先判 Android；
// iPadOS 13+ 的桌面模式 UA 会伪装成 "Macintosh"，故先判 iPhone/iPad/iPod。
func parseOS(ua string) string {
	switch {
	case containsAny(ua, "iPhone", "iPad", "iPod", "iOS "):
		return OSIOS
	case contains(ua, "Android"):
		return OSAndroid
	case contains(ua, "Windows"):
		return OSWindows
	case containsAny(ua, "Mac OS X", "Macintosh", "macOS"):
		return OSMacOS
	case containsAny(ua, "Linux", "X11", "CrOS"):
		return OSLinux
	default:
		return ""
	}
}

// parseBrowser 识别浏览器。顺序不可调换：
//
//	Edg   → Edge 全系（桌面 Edg/、Android EdgA/、iOS EdgiOS/、旧版 Edge/）
//	OPR   → Opera 全系（OPR/、OPiOS/、旧版 Opera）
//	Firefox / FxiOS
//	Chrome / Chromium / CriOS（必须排在 Edge、Opera 之后）
//	Safari（必须垫底，前面几家的 UA 都带 Safari 后缀）
func parseBrowser(ua string) string {
	switch {
	case containsAny(ua, "Edg/", "EdgA/", "EdgiOS/", "Edge/"):
		return BrowserEdge
	case containsAny(ua, "OPR/", "OPiOS/", "Opera"):
		return BrowserOpera
	case containsAny(ua, "Firefox/", "FxiOS/"):
		return BrowserFirefox
	case containsAny(ua, "Chrome/", "Chromium/", "CriOS/"):
		return BrowserChrome
	case contains(ua, "Safari/") && contains(ua, "AppleWebKit"):
		return BrowserSafari
	default:
		return ""
	}
}

// parseDevice 识别设备类型。
// 无法判定操作系统时不硬猜 Desktop（curl、脚本等非浏览器 UA 应留空）。
func parseDevice(ua string, os string) string {
	switch {
	case containsAny(ua, "iPad", "Tablet", "PlayBook", "Silk/"):
		return DeviceTablet
	// Android 平板的约定：含 Android 但不含 Mobile
	case os == OSAndroid && !contains(ua, "Mobile"):
		return DeviceTablet
	case containsAny(ua, "Mobile", "iPhone", "iPod", "Windows Phone"):
		return DeviceMobile
	case os == OSWindows, os == OSMacOS, os == OSLinux:
		return DeviceDesktop
	default:
		return ""
	}
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
