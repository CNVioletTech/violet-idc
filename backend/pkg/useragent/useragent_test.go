package useragent

import "testing"

func TestParse(t *testing.T) {
	cases := []struct {
		name    string
		ua      string
		os      string
		browser string
		device  string
	}{
		{
			// 最容易写错的一条：Edge 的 UA 里同时含 Chrome / Safari，
			// 若匹配顺序不对会被识别成 Chrome。
			name:    "edge on windows must not be detected as chrome",
			ua:      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36 Edg/120.0.2210.91",
			os:      OSWindows,
			browser: BrowserEdge,
			device:  DeviceDesktop,
		},
		{
			name:    "edge legacy on windows",
			ua:      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/64.0.3282.140 Safari/537.36 Edge/17.17134",
			os:      OSWindows,
			browser: BrowserEdge,
			device:  DeviceDesktop,
		},
		{
			name:    "edge on android is mobile edge",
			ua:      "Mozilla/5.0 (Linux; Android 13; SM-S901B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36 EdgA/120.0.2210.89",
			os:      OSAndroid,
			browser: BrowserEdge,
			device:  DeviceMobile,
		},
		{
			// Opera 同样含 Chrome，必须先判 OPR。
			name:    "opera must not be detected as chrome",
			ua:      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 OPR/105.0.0.0",
			os:      OSWindows,
			browser: BrowserOpera,
			device:  DeviceDesktop,
		},
		{
			name:    "chrome on macos",
			ua:      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36",
			os:      OSMacOS,
			browser: BrowserChrome,
			device:  DeviceDesktop,
		},
		{
			// Chrome 的 UA 也带 Safari 后缀，Safari 必须垫底判断。
			name:    "safari on macos",
			ua:      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.1 Safari/605.1.15",
			os:      OSMacOS,
			browser: BrowserSafari,
			device:  DeviceDesktop,
		},
		{
			name:    "safari on iphone",
			ua:      "Mozilla/5.0 (iPhone; CPU iPhone OS 17_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.1 Mobile/15E148 Safari/604.1",
			os:      OSIOS,
			browser: BrowserSafari,
			device:  DeviceMobile,
		},
		{
			// iPad 的 UA 里含 "Mac OS X"，不能被判成 macOS。
			name:    "safari on ipad is ios tablet",
			ua:      "Mozilla/5.0 (iPad; CPU OS 17_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.1 Mobile/15E148 Safari/604.1",
			os:      OSIOS,
			browser: BrowserSafari,
			device:  DeviceTablet,
		},
		{
			// iOS 上的 Chrome 用 CriOS 标识。
			name:    "chrome on ios",
			ua:      "Mozilla/5.0 (iPhone; CPU iPhone OS 17_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/120.0.6099.119 Mobile/15E148 Safari/604.1",
			os:      OSIOS,
			browser: BrowserChrome,
			device:  DeviceMobile,
		},
		{
			// Android 的 UA 含 "Linux"，不能被判成 Linux。
			name:    "chrome on android phone",
			ua:      "Mozilla/5.0 (Linux; Android 13; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36",
			os:      OSAndroid,
			browser: BrowserChrome,
			device:  DeviceMobile,
		},
		{
			name:    "chrome on android tablet has no mobile token",
			ua:      "Mozilla/5.0 (Linux; Android 13; SM-X710) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
			os:      OSAndroid,
			browser: BrowserChrome,
			device:  DeviceTablet,
		},
		{
			name:    "firefox on linux",
			ua:      "Mozilla/5.0 (X11; Linux x86_64; rv:121.0) Gecko/20100101 Firefox/121.0",
			os:      OSLinux,
			browser: BrowserFirefox,
			device:  DeviceDesktop,
		},
		{
			name:    "firefox on windows",
			ua:      "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:121.0) Gecko/20100101 Firefox/121.0",
			os:      OSWindows,
			browser: BrowserFirefox,
			device:  DeviceDesktop,
		},
		{
			// 非浏览器 UA：识别不出来就全空，不塞 Unknown。
			name:    "curl yields empty fields",
			ua:      "curl/8.4.0",
			os:      "",
			browser: "",
			device:  "",
		},
		{
			name:    "empty ua yields empty fields",
			ua:      "",
			os:      "",
			browser: "",
			device:  "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			os, browser, device := Parse(tc.ua)
			if os != tc.os {
				t.Errorf("os = %q, want %q", os, tc.os)
			}
			if browser != tc.browser {
				t.Errorf("browser = %q, want %q", browser, tc.browser)
			}
			if device != tc.device {
				t.Errorf("device = %q, want %q", device, tc.device)
			}
		})
	}
}
