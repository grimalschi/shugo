package compile

import (
	"strings"
	"testing"
)

func TestSPAAssetPrefix(t *testing.T) {
	for _, tt := range []struct{ route, key string }{
		{"/", "~00"},
		{"/admin", "admin"},
		{"/Admin", "~41dmin"},
		{"/account/reports", "account~2freports"},
		{"/a/b", "a~2fb"},
		{"/a~2fb", "a~7e2fb"},
		{"/café", "caf~c3~a9"},
		{"/" + strings.Repeat("x", 180), strings.Repeat("x", 180)},
		{"/" + strings.Repeat("x", 181), "~h76e29315e1a3d344a52e9cc489564f1500ed1198c12ca2ffd8b6649a6e986261"},
	} {
		if got, want := spaAssetPrefix(tt.route), "/_assets/spa/"+tt.key+"/"; got != want {
			t.Errorf("SPA asset prefix for %q = %q, want %q", tt.route, got, want)
		}
	}
}
