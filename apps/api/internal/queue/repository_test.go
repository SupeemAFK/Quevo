package queue

import (
	"fmt"
	"testing"
)

type postgresStateError string

func (e postgresStateError) Error() string    { return string(e) }
func (e postgresStateError) SQLState() string { return string(e) }

func TestDefinitivePostgresCommitFailure(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "server rejected commit", err: postgresStateError("23514"), want: true},
		{name: "wrapped server rejection", err: fmt.Errorf("commit failed: %w", postgresStateError("23514")), want: true},
		{name: "connection failure", err: postgresStateError("08006"), want: false},
		{name: "unknown transaction resolution", err: postgresStateError("08007"), want: false},
		{name: "unknown statement completion", err: postgresStateError("40003"), want: false},
		{name: "transport error", err: fmt.Errorf("connection reset"), want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isDefinitivePostgresCommitFailure(test.err); got != test.want {
				t.Fatalf("isDefinitivePostgresCommitFailure(%v) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}
