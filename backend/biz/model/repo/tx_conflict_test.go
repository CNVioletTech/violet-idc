package repo

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// 第四轮复核 P2①：只有死锁（40P01）、串行化失败（40001）算「整个事务被回滚、可以原样重做」，包了几层也认得出来。
func TestIsTxConflict(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&pgconn.PgError{Code: "40P01"}, true},
		{&pgconn.PgError{Code: "40001"}, true},
		{fmt.Errorf("renew service_instance 1: %w", &pgconn.PgError{Code: "40P01"}), true},
		{&pgconn.PgError{Code: "23505"}, false},
		{errors.New("deadlock detected"), false},
		{nil, false},
	} {
		if got := IsTxConflict(c.err); got != c.want {
			t.Errorf("IsTxConflict(%v) = %v，想要 %v", c.err, got, c.want)
		}
	}
}
