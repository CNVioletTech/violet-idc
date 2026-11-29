package codegen

import (
	"os"
	"regexp"
	"strings"
)

func GetModuleName() string {
	data, err := os.ReadFile("go.mod")
	if err == nil {
		lines := strings.Split(string(data), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "module ") {
				moduleName := strings.TrimPrefix(line, "module ")
				moduleName = strings.TrimSpace(moduleName)
				if moduleName != "" {
					return moduleName
				}
			}
		}
	}

	return "Printf/backend_template"
}

// AcronymFixes contains mappings for incorrectly split acronyms.
// Add new entries here when you encounter new acronyms that get wrongly split.
var AcronymFixes = map[string]string{
	"o_auth":  "oauth",
	"o_auth2": "oauth2",
	"u_r_l":   "url",
	"u_r_i":   "uri",
	"a_p_i":   "api",
	"h_t_t_p": "http",
	"j_s_o_n": "json",
	"x_m_l":   "xml",
	"h_t_m_l": "html",
	"c_s_s":   "css",
	"s_q_l":   "sql",
	"u_u_i_d": "uuid",
	"u_i_d":   "uid",
	"g_i_d":   "gid",
	"i_p":     "ip",
	"t_c_p":   "tcp",
	"u_d_p":   "udp",
	"r_p_c":   "rpc",
	"g_r_p_c": "grpc",
	"j_w_t":   "jwt",
	"s_s_l":   "ssl",
	"t_l_s":   "tls",
	"s_s_h":   "ssh",
	"a_w_s":   "aws",
	"g_c_p":   "gcp",
	"c_p_u":   "cpu",
	"g_p_u":   "gpu",
	"r_a_m":   "ram",
	"r_o_m":   "rom",
	"s_s_d":   "ssd",
	"h_d_d":   "hdd",
	"d_n_s":   "dns",
	"c_d_n":   "cdn",
	"p_d_f":   "pdf",
	"p_n_g":   "png",
	"j_p_g":   "jpg",
	"g_i_f":   "gif",
	"s_v_g":   "svg",
	"q_r":     "qr",
	"i_d":     "id",
}

var (
	re1 = regexp.MustCompile("([A-Z]+)([A-Z][a-z])")
	re2 = regexp.MustCompile("([a-z0-9])([A-Z])")
)

// ToSnakeCase converts a CamelCase string to snake_case.
// It correctly handles common acronyms like OAuth, URL, HTTP, API, ID.
// To add support for new acronyms, update the AcronymFixes map above.
func ToSnakeCase(s string) string {
	s = re1.ReplaceAllString(s, "${1}_${2}")
	s = re2.ReplaceAllString(s, "${1}_${2}")
	s = strings.ToLower(s)

	for wrong, correct := range AcronymFixes {
		s = strings.ReplaceAll(s, wrong, correct)
	}

	return s
}
