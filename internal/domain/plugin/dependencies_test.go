package plugin

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestStartOrder(t *testing.T) {
	node := func(names ...string) Node {
		d := map[string]string{}
		for _, n := range names {
			d[n] = "^1"
		}
		return Node{Version: "1.0.0", Dependencies: d}
	}
	g := map[string]Node{"app": node("beta", "alpha", "live"), "alpha": node("shared"), "beta": node("shared"), "shared": node(), "live": {Running: true, Version: "1.2.0"}}
	if order, e := StartOrder("app", g); e != nil || !reflect.DeepEqual(order, []string{"shared", "alpha", "beta", "app"}) {
		t.Fatal(order, e)
	}
	if order, e := StartOrder("live", g); e != nil || len(order) != 0 {
		t.Fatal(order, e)
	}
	if _, e := StartOrder("absent", g); !errors.Is(e, ErrMissing) {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		n    Node
		want string
	}{{node("gone"), "missing dependency"}, {node("app"), "dependency cycle"}, {Node{Version: "2.0.0"}, "incompatible dependency"}, {Node{Version: "1.1.0", InvalidReason: "duplicate bundle"}, "duplicate bundle"}} {
		g["beta"] = tc.n
		if order, e := StartOrder("app", g); e == nil || !strings.Contains(e.Error(), tc.want) || len(order) != 0 {
			t.Fatal(order, e)
		}
	}
}
