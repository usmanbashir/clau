package main

import (
	"reflect"
	"testing"
)

func TestFlagValues(t *testing.T) {
	sp := []string{"--model", "-m"}
	cases := []struct{ args, want []string }{
		{[]string{"--model", "x"}, []string{"x"}},
		{[]string{"--model=x"}, []string{"x"}},
		{[]string{"-m", "x"}, []string{"x"}},
		{[]string{"-mx"}, []string{"x"}},
		{[]string{"-m=x"}, []string{"x"}},
		{[]string{"--model"}, []string{""}},
		{[]string{"hi", "--model", "a", "--model=b"}, []string{"a", "b"}},
		{[]string{"--modelx", "y"}, nil},
		{[]string{"explain --model"}, nil},
		{[]string{"--", "--model", "x"}, nil},
	}
	for _, c := range cases {
		if got := flagValues(c.args, sp, true); !reflect.DeepEqual(got, c.want) {
			t.Errorf("flagValues(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

// A flag-style tool may have no spelling for a value; nothing is passed.
func TestFlagAdapterWithoutSpellings(t *testing.T) {
	a := flagAdapter{}
	if got := a.modelArgs("x"); got != nil {
		t.Errorf("modelArgs = %q, want nil", got)
	}
	if got := a.effortArgs("high"); got != nil {
		t.Errorf("effortArgs = %q, want nil", got)
	}
	if a.setsModel([]string{"--model", "x"}) || a.setsEffort([]string{"--effort", "low"}) {
		t.Error("an adapter with no spellings sets nothing")
	}
}
