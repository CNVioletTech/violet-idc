package approval_service

// 复查第二轮「以后再说」第 1 条：认领过期（claimTTL）之后另一个人重新认领、执行成功了，原来那次最后失败，
// 收尾时把别人的进度行整行删掉（或者撤掉别人正在执行的认领）。
// 真实的四类单据钱不会动两次（原逻辑都有行锁和状态检查，依据见报告），这里钉住的是审批记账：
// 收尾只撤自己的认领。假单据的夹具在 claim_internal_test.go。

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 认领过期后另一个人重新认领并执行成功；原来那次随后失败：收尾只撤自己的认领，
// 不删别人已经收好尾的进度行、不动别人的记录。
func TestStaleFinishLeavesOthersAlone(t *testing.T) {
	release := make(chan struct{})
	var calls atomic.Int32
	d := newFakeDoc(t, func(ctx context.Context, d *fakeDoc) *Fail {
		if calls.Add(1) == 1 {
			<-release // 第一个人的原逻辑一直没结束（比如上游很慢）
			return fail(60841)
		}
		d.moveMoney(ctx)
		return nil
	})
	done := make(chan *Fail, 1)
	// asSuper 里库中没有超管角色时会 t.Skipf：只能在测试主 goroutine 里调，别的 goroutine 里 Skip 只退出那个 goroutine，
	// done 永远等不到，整包卡到超时（第四轮复核顺带发现）。先在这里取好再交给 goroutine。
	c911 := asSuper(t, 911)
	go func() {
		_, f := Approve(context.Background(), c911, d.k.Type, d.id, ActionInput{})
		done <- f
	}()
	for i := 0; i < 100 && d.progress(t) != "pending:true:911"; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if got := d.progress(t); got != "pending:true:911" {
		close(release)
		t.Fatalf("第一个人应已认领，得到 %q", got)
	}
	// 模拟第一个人的执行已经超过认领有效期
	_, _ = globals.DB.Pool.Exec(context.Background(), `
		UPDATE approval_progress SET executing_since = executing_since - interval '11 minutes' WHERE biz_type = $1 AND biz_id = $2`, d.k.Type, d.id)
	if _, f := Approve(context.Background(), asSuper(t, 912), d.k.Type, d.id, ActionInput{}); f != nil {
		close(release)
		t.Fatalf("认领过期后第二个人应能审，得到 %v", f)
	}
	close(release)
	if f := <-done; f == nil || f.Code != 60841 {
		t.Fatalf("第一个人的原逻辑应失败，得到 %v", f)
	}
	if got := d.progress(t); got != "approved:false:0" {
		t.Fatalf("第一个人失败后的收尾不能动第二个人收好的进度，得到 %q（空 = 进度行被删了）", got)
	}
	if got := d.records(t); got != "approve:center:true:912" {
		t.Fatalf("记录应只有第二个人的那一条，得到 %q", got)
	}
}

// 认领过期后另一个人重新认领、还在执行；原来那次随后失败：不能把别人正在执行的认领撤掉。
func TestStaleFinishKeepsOthersClaim(t *testing.T) {
	release1, release2 := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	d := newFakeDoc(t, func(ctx context.Context, d *fakeDoc) *Fail {
		switch calls.Add(1) {
		case 1:
			<-release1
			return fail(60841)
		default:
			<-release2
			d.moveMoney(ctx)
			return nil
		}
	})
	// 先让单据有一行进度（不是这一次新建的），走「撤认领」而不是「删整行」那条路
	_, _ = globals.DB.Pool.Exec(context.Background(), `
		INSERT INTO approval_progress (biz_type, biz_id, steps, allow_same_approver, current_step, status, started_at, created_at, updated_at)
		VALUES ($1, $2, '[{"name":"审核","role_ids":[]}]'::jsonb, true, 1, 'pending', NOW(), NOW(), NOW())`, d.k.Type, d.id)
	first, second := make(chan *Fail, 1), make(chan *Fail, 1)
	c921, c922 := asSuper(t, 921), asSuper(t, 922) // 在主 goroutine 里取（见上一条用例的说明）
	go func() {
		_, f := Approve(context.Background(), c921, d.k.Type, d.id, ActionInput{})
		first <- f
	}()
	for i := 0; i < 100 && d.progress(t) != "pending:true:921"; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	_, _ = globals.DB.Pool.Exec(context.Background(), `
		UPDATE approval_progress SET executing_since = executing_since - interval '11 minutes' WHERE biz_type = $1 AND biz_id = $2`, d.k.Type, d.id)
	go func() {
		_, f := Approve(context.Background(), c922, d.k.Type, d.id, ActionInput{})
		second <- f
	}()
	for i := 0; i < 100 && d.progress(t) != "pending:true:922"; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	close(release1)
	<-first
	if got := d.progress(t); got != "pending:true:922" {
		close(release2)
		t.Fatalf("第一个人失败后的收尾不能撤掉第二个人正在执行的认领，得到 %q", got)
	}
	close(release2)
	if f := <-second; f != nil {
		t.Fatalf("第二个人应成功，得到 %v", f)
	}
	if got := d.progress(t); got != "approved:false:0" {
		t.Fatalf("第二个人成功后进度应收尾，得到 %q", got)
	}
}
