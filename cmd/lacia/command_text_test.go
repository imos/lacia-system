package main

import (
	"os"
	"testing"
)

func TestCommandTextReadsStandardInputForNoneOrDash(t *testing.T) {
	cases := []struct {
		args        []string
		stdin, want string
	}{
		{[]string{"二つの", "語"}, "使いません", "二つの 語"},
		{nil, "  一行目\n二行目\n", "  一行目\n二行目\n"},
		{[]string{"-"}, "標準入力です\n", "標準入力です\n"},
	}
	for _, c := range cases {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		w.WriteString(c.stdin)
		w.Close()
		usual := os.Stdin
		os.Stdin = r
		got, err := commandText(c.args)
		os.Stdin = usual
		r.Close()
		if err != nil || got != c.want {
			t.Errorf("commandText(%q) = %q, %v; want %q", c.args, got, err, c.want)
		}
	}
}
