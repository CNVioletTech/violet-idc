package copy

import (
	"Printf/backend_template/pkg/postgres/types"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"testing"
	"time"
)

type benchSrc struct {
	ID        int64
	Username  string
	Email     zeronull.Text
	Status    int16
	CreatedAt types.JsonTime
}

type benchDst struct {
	ID        int64
	Username  string
	Email     string
	Status    int16
	CreatedAt string
}

func BenchmarkCopy_Normal(b *testing.B) {
	src := benchSrc{
		ID:        1,
		Username:  "admin",
		Email:     zeronull.Text("test@example.com"),
		Status:    1,
		CreatedAt: types.JsonTime(time.Now()),
	}
	dst := benchDst{}
	copier := New(Tag("copy"))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copier.Copy(&dst, &src)
	}
}

func BenchmarkCopy_Zero(b *testing.B) {
	src := benchSrc{
		ID:        1,
		Username:  "admin",
		Email:     zeronull.Text("test@example.com"),
		Status:    1,
		CreatedAt: types.JsonTime(time.Now()),
	}
	dst := benchDst{}
	copier := New(Tag("copy"), Zero())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copier.Copy(&dst, &src)
	}
}
