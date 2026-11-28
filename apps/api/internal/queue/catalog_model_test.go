package queue

import (
	"strings"
	"testing"
)

func TestNormalizeServiceName(t *testing.T) {
	for _, test := range []struct {
		name string
		in   string
		want string
		ok   bool
	}{
		{name: "trims surrounding whitespace", in: "  Account Opening  ", want: "Account Opening", ok: true},
		{name: "allows an eighty-rune name", in: strings.Repeat("a", 80), want: strings.Repeat("a", 80), ok: true},
		{name: "allows multibyte characters", in: strings.Repeat("é", 80), want: strings.Repeat("é", 80), ok: true},
		{name: "rejects an empty name", in: "", ok: false},
		{name: "rejects a whitespace-only name", in: "   ", ok: false},
		{name: "rejects a name longer than eighty runes", in: strings.Repeat("a", 81), ok: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, ok := normalizeServiceName(test.in)
			if ok != test.ok || got != test.want {
				t.Fatalf("normalizeServiceName(%q) = (%q, %v); want (%q, %v)", test.in, got, ok, test.want, test.ok)
			}
		})
	}
}
