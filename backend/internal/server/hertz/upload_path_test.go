package server

import "testing"

func TestUploadPathDenied(t *testing.T) {
	cases := map[string]bool{
		"/uploads/2026/09/a.png":                    false,
		"/uploads/migrations-banner.png":            false,
		"/uploads/avatars/x.jpg":                    false,
		"/uploads/migrations":                       true,
		"/uploads/migrations/":                      true,
		"/uploads/migrations/site.sql.gz":           true,
		"/uploads/Migrations/site.sql":              true,
		"/uploads/./migrations/site.sql":            true,
		"/uploads/migrations/.parts/abc.part":       true,
		"/uploads/2026/.fasthttp.gz":                true,
		"/uploads/.parts/abc.part":                  true,
		"/uploads/2026/../migrations/site.sql":      true,
		"/uploads/private/tickets/2026/11/27/a.png": true,
		"/uploads/Private/tickets/a.pdf":            true,
		"/uploads/private-banner.png":               false,
	}
	for p, want := range cases {
		if got := uploadPathDenied(p); got != want {
			t.Errorf("%s: got %v want %v", p, got, want)
		}
	}
}
