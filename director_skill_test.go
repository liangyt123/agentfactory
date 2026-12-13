package main

import (
	"encoding/json"
	"testing"
)

func TestDirectorSkillPairedPolicy(t *testing.T) {
	cases := []struct {
		raw, want string
		rollback  bool
	}{
		{`[{"id":"1","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":5}},{"id":"2","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":10}}]`, "promote", false},
		{`[{"id":"1","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":5}},{"id":"2","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":11}}]`, "retain_active", false},
		{`[{"id":"1","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":11}},{"id":"2","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":10}}]`, "rollback", true},
		{`[{"id":"1","baseline":{"passed":false,"loss":10},"candidate":{"passed":true,"loss":11}},{"id":"2","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":10}}]`, "retain_active", true},
		{`[{"id":"1","baseline":{"passed":true,"loss":10},"candidate":{"passed":true,"loss":1}}]`, "", false},
	}
	for _, c := range cases {
		got, e := directorSkillPolicy(json.RawMessage(c.raw), c.rollback)
		if got != c.want || (e != nil) != (c.want == "") {
			t.Fatalf("got %q %v; want %q", got, e, c.want)
		}
	}
}
