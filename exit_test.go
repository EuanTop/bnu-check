package main

import (
	"io"
	"testing"
)

func TestBatchExit(t *testing.T) {
	for _, tc := range []struct {
		code, status   string
		normal, strict int
	}{
		{"body_leading", "fail", 1, 1},
		{"body_leading", "review", 3, 3},
		{"body_leading", "skip", 3, 3},
		{"body_size", "pass", 0, 0},
		{"appendix_title", "skip", 0, 3},
	} {
		r := Report{Counts: map[string]int{tc.status: 1}, Checks: []*Check{{Code: tc.code, Status: tc.status}}}
		if r.exitCode(false) != tc.normal || r.exitCode(true) != tc.strict {
			t.Errorf("batch status for %+v", tc)
		}
	}
	r := Report{Counts: map[string]int{"fail": 1, "review": 1, "skip": 1}}
	if r.exitCode(true) != 1 {
		t.Fatal("fail must take precedence")
	}
	o, err := parse([]string{"论文.pdf", "--check", "--strict"}, io.Discard)
	if err != nil || !o.strict || !o.check {
		t.Fatal("strict mode flag not applied")
	}
}
