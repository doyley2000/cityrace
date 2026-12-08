package races

import (
	"reflect"
	"testing"
)

func TestInitialStops(t *testing.T) {
	cases := []struct {
		name string
		doc  string
		want []Stop
	}{
		{"linear", `{"route":{"mode":"linear"},"stops":[{"id":"a"},{"id":"b"},{"id":"c"}]}`,
			[]Stop{{"a", "visible"}, {"b", "locked"}, {"c", "locked"}}},
		{"nonlinear, all open", `{"route":{"mode":"nonlinear"},"stops":[{"id":"a"},{"id":"b"}]}`,
			[]Stop{{"a", "visible"}, {"b", "visible"}}},
		{"nonlinear, reveal after", `{"route":{"mode":"nonlinear"},"stops":[{"id":"a"},{"id":"b","reveal_after_stop_ids":["a"]}]}`,
			[]Stop{{"a", "visible"}, {"b", "locked"}}},
		{"nonlinear, pinned first stop", `{"route":{"mode":"nonlinear","first_stop_id":"b"},"stops":[{"id":"a"},{"id":"b"}]}`,
			[]Stop{{"a", "locked"}, {"b", "visible"}}},
		{"no stops", `{}`, []Stop{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := InitialStops([]byte(c.doc)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
