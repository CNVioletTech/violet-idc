package storefront

import "strings"

// 「支持的系统与应用」里常见名称的内置图标与品牌色。
// 按名称里的关键字匹配（不分大小写），写在前面的优先；认不出的名称显示首字色块，
// 后台也可以给某一项单独上传图标。
var osIcons = []struct {
	Keys  []string
	File  string
	Color string
}{
	{[]string{"windows"}, "windows", "#0078d4"},
	{[]string{"debian"}, "debian", "#a81d33"},
	{[]string{"ubuntu"}, "ubuntu", "#e95420"},
	{[]string{"centos"}, "centos", "#262577"},
	{[]string{"rocky"}, "rockylinux", "#10b981"},
	{[]string{"alma"}, "almalinux", "#0f4266"},
	{[]string{"fedora"}, "fedora", "#51a2da"},
	{[]string{"arch"}, "archlinux", "#1793d1"},
	{[]string{"suse"}, "opensuse", "#73ba25"},
	{[]string{"freebsd"}, "freebsd", "#ab2b28"},
	{[]string{"alpine"}, "alpinelinux", "#0d597f"},
	{[]string{"red hat", "redhat", "rhel"}, "redhat", "#ee0000"},
	{[]string{"docker"}, "docker", "#2496ed"},
	{[]string{"wordpress"}, "wordpress", "#21759b"},
	{[]string{"nginx"}, "nginx", "#009639"},
	{[]string{"mysql"}, "mysql", "#4479a1"},
	{[]string{"linux"}, "linux", "#1f2733"},
}

// OSIcon 按名称找内置图标：返回图标地址和品牌色；认不出返回空。
func OSIcon(name string) (url, color string) {
	n := strings.ToLower(name)
	for _, o := range osIcons {
		for _, k := range o.Keys {
			if strings.Contains(n, k) {
				return AssetURL("img/os/" + o.File + ".svg"), o.Color
			}
		}
	}
	return "", ""
}
