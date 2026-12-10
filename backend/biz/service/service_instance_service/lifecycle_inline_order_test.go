package service_instance_service

// 当场同步并发乱序（复查「以后再说」第 1 条）：变配 A 正在当场调上游（很慢）时又来了变配 B。
// 以前两边都看到「没有在办的任务」、都当场调上游，谁后到上游谁说了算；现在 A 先落「执行中」的占位，
// B 看到它就改成排队，等 A 结束后再执行，上游最后是 B 的规格。

import (
	"errors"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
)

func TestInlineSyncPlaceholderSerializes(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(rvFakeName)
	si := f.buyActive(f.product(rvFakeName, f.endpoint(rvFakeName, true)))

	// A：当场同步，上游卡住
	rvFail.Store(false)
	rvBlocking.Store(true)
	aDone := make(chan SyncOutcome, 1)
	go func() {
		aDone <- SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade,
			Specs: map[string]any{"cpu": 2}})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for rvCalls.Load() == 0 || len(f.openPlaceholder(si.Id)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("A 没开始调上游 / 没落占位任务")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// B：此时到达，应改成排队（不当场调上游）
	bDone := make(chan SyncOutcome, 1)
	go func() {
		bDone <- SyncRemote(ctx, loadInstanceAnyState(ctx, si.Id), SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade,
			Specs: map[string]any{"cpu": 4}})
	}()
	var b SyncOutcome
	select {
	case b = <-bDone:
	case <-time.After(3 * time.Second):
		// 以前的行为：B 也当场调上游，卡在同一个上游调用上
		rvBlock <- errors.New("x")
		rvBlock <- nil
		t.Fatal("A 在当场同步时，B 不应也当场调上游（应排队）")
	}
	if b.Done || b.TaskID == 0 || b.Note != "queued" {
		t.Fatalf("B 应排队: %+v", b)
	}

	// A 成功；B 随后被踢起来执行，上游最后是 B 的规格
	rvBlock <- nil
	a := <-aDone
	rvBlocking.Store(false)
	if !a.Done || a.TaskID != 0 {
		t.Fatalf("A 应当场成功: %+v", a)
	}
	waitSettled(f, b.TaskID)
	if tk := f.task(b.TaskID); tk.Status != entity.TaskStatusSucceeded {
		f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, b.TaskID)
		f.runTaskNow(b.TaskID)
	}
	rvMu.Lock()
	last := rvLastSpecs
	rvMu.Unlock()
	if anyToInt64(last["cpu"]) != 4 {
		t.Fatalf("上游最后应是 B 的规格 cpu=4，得到 %v", last)
	}
}

// openPlaceholder 这台机器上「执行中」的任务。
func (f *chanFixture) openPlaceholder(siID int64) []int64 {
	rows, err := f.query(`SELECT id FROM provision_tasks WHERE service_instance_id = $1 AND status = 'running'`, siID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
