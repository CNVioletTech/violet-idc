package postgres

import (
	"errors"
	"testing"
)

// 用户 / 库不存在、口令不对时不再重试十次：等多久都不会自己好。
func TestPermanentConnError(t *testing.T) {
	cases := map[string]bool{
		`failed to connect to user=a database=b: server error: FATAL: role "a" does not exist (SQLSTATE 28000)`: true,
		`failed to connect: FATAL: password authentication failed for user "a" (SQLSTATE 28P01)`:                true,
		`failed to connect: FATAL: database "b" does not exist (SQLSTATE 3D000)`:                                true,
		`failed to connect to host=127.0.0.1: dial tcp 127.0.0.1:5432: connect: connection refused`:             false,
		`failed to connect: FATAL: the database system is starting up (SQLSTATE 57P03)`:                         false,
	}
	for msg, want := range cases {
		if got := permanentConnError(errors.New(msg)); got != want {
			t.Errorf("%s → %v, want %v", msg, got, want)
		}
	}
	if permanentConnError(nil) {
		t.Error("nil")
	}
}
