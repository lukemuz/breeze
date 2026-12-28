package server

import "testing"

func TestPhonesSeeNoPathsOutsideHome(t *testing.T) {
	for _, c := range []struct {
		path string
		here bool
		want string
	}{{"/mnt/work/shop", false, "shop"}, {"/mnt/work/shop", true, "/mnt/work/shop"}, {"~/code", false, "~/code"}} {
		if got := readable(c.path, c.here); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}
