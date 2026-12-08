package virt

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestTaskCancelStateMachine RUN-11 取消状态机：
//   - 取消请求进入 cancelling（未确认），任务体继续收敛；
//   - 副作用确认停止（ErrTaskCanceled / context.Canceled / 正常结束）→ canceled；
//   - 副作用未确认（断连、对账超时等普通错误）→ error（取消未确认），
//     不伪造已停止。
func TestTaskCancelStateMachine(t *testing.T) {
	t.Run("confirm-by-sentinel", func(t *testing.T) {
		m := NewTaskManager()
		tsk := m.Start("create", "vm1", func() {})
		tsk.Cancel()
		if got := tsk.Snapshot().Status; got != "cancelling" {
			t.Fatalf("status after Cancel = %s; want cancelling", got)
		}
		tsk.finish(ErrTaskCanceled)
		s := tsk.Snapshot()
		if s.Status != "canceled" || s.Err != "" {
			t.Fatalf("finish(ErrTaskCanceled): status=%s err=%q; want canceled/空", s.Status, s.Err)
		}
	})
	t.Run("confirm-by-ctx-cancel", func(t *testing.T) {
		m := NewTaskManager()
		ctx, cancel := context.WithCancel(context.Background())
		tsk := m.Start("uninstall", "incus", cancel)
		tsk.Cancel() // 触发 ctx 取消，本地子进程被终止 → context.Canceled
		<-ctx.Done()
		tsk.finish(context.Canceled)
		if got := tsk.Snapshot().Status; got != "canceled" {
			t.Fatalf("finish(context.Canceled) status = %s; want canceled", got)
		}
	})
	t.Run("confirm-by-clean-exit", func(t *testing.T) {
		m := NewTaskManager()
		tsk := m.Start("install", "kvm", func() {})
		tsk.Cancel()
		tsk.finish(nil) // 取消请求后任务体干净收尾（副作用已停止）
		if got := tsk.Snapshot().Status; got != "canceled" {
			t.Fatalf("finish(nil) status = %s; want canceled", got)
		}
	})
	t.Run("unconfirmed-not-faked", func(t *testing.T) {
		m := NewTaskManager()
		tsk := m.Start("create", "vm2", func() {})
		tsk.Cancel()
		// 断连/对账超时：副作用状态未知——不得标记为已取消。
		tsk.finish(errors.New("取消对账超时（状态未知，可能仍在远端执行）"))
		s := tsk.Snapshot()
		if s.Status != "error" {
			t.Fatalf("status = %s; want error（未伪造已停止）", s.Status)
		}
		if !strings.Contains(s.Err, "取消未确认") {
			t.Fatalf("err = %q; want 取消未确认 前缀", s.Err)
		}
	})
	t.Run("normal-finish-unaffected", func(t *testing.T) {
		m := NewTaskManager()
		tsk := m.Start("download", "iso", func() {})
		tsk.finish(nil)
		if s := tsk.Snapshot(); s.Status != "done" || s.Progress != 100 {
			t.Fatalf("done path changed: status=%s progress=%d", s.Status, s.Progress)
		}
		tsk2 := m.Start("download", "iso2", func() {})
		tsk2.finish(errors.New("boom"))
		if s := tsk2.Snapshot(); s.Status != "error" || s.Err != "boom" {
			t.Fatalf("error path changed: status=%s err=%q", s.Status, s.Err)
		}
	})
	t.Run("double-cancel-idempotent", func(t *testing.T) {
		m := NewTaskManager()
		ctx, cancel := context.WithCancel(context.Background())
		tsk := m.Start("create", "vm3", cancel)
		tsk.Cancel()
		tsk.Cancel() // context.CancelFunc 幂等，重复请求无害
		if err := ctx.Err(); !errors.Is(err, context.Canceled) {
			t.Fatalf("ctx not canceled: %v", err)
		}
		if got := tsk.Snapshot().Status; got != "cancelling" {
			t.Fatalf("status = %s; want cancelling", got)
		}
		tsk.finish(ErrTaskCanceled)
		tsk.finish(nil) // 已收敛，重复 finish 忽略
		if got := tsk.Snapshot().Status; got != "canceled" {
			t.Fatalf("status = %s; want canceled", got)
		}
	})
}