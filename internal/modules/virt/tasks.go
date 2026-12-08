// tasks.go —— 异步任务与进度（docs/Virtualization-Plan.md §6.11）。
// 照漏洞修复任务（vulnscan/fix.go）的做法：内存状态加环形日志，保留最近若干个。
// 创建、安装、ISO 下载都走任务表，前端轮询进度；支持取消。
package virt

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrTaskCanceled RUN-11 取消哨兵：任务取消且副作用已确认停止（Incus
// operation 对账为 cancelled 终态、本地/远端进程已被终止）。未确认停止的
// 中断必须返回普通错误，由 finish 收敛为「取消未确认」，不伪造已停止。
var ErrTaskCanceled = errors.New("已取消")

// Task 一个长任务（内存态，面板重启丢失可接受——引擎侧操作不受影响）。
// 创建、安装、ISO 下载都走任务表，前端轮询进度；支持取消。
type Task struct {
	ID       string    `json:"id"`
	Action   string    `json:"action"` // install | uninstall | create | download | upload
	Target   string    `json:"target"` // 入口 kind / 实例名 / 镜像名
	// Status 状态机（RUN-11）：running → cancelling（已请求取消，副作用
	// 未确认）→ canceled（副作用已确认停止）；或 running → done / error。
	Status   string    `json:"status"` // running | cancelling | done | error | canceled
	Step     string    `json:"step"`
	Progress int       `json:"progress"`
	Logs     []string  `json:"logs"`
	Err      string    `json:"err,omitempty"`
	StartAt  time.Time `json:"start_at"`

	mu     sync.Mutex
	cancel context_CancelFunc
}

// context_CancelFunc 从 context 包解耦的取消函数别名。
type context_CancelFunc = func()

// context_Canceled context 包的取消错误值（任务 ctx 被用户取消时 execx
// 返回该值，本地子进程已被终止，副作用视为确认停止）。
var context_Canceled = context.Canceled

const maxTaskLogs = 400

// logf 追加一行日志（带时间戳，环形保留）。
func (t *Task) logf(format string, a ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Logs = append(t.Logs, time.Now().Format("15:04:05")+" "+fmt.Sprintf(format, a...))
	if len(t.Logs) > maxTaskLogs {
		t.Logs = t.Logs[len(t.Logs)-maxTaskLogs:]
	}
}

// setStep 更新步骤与进度。
func (t *Task) setStep(step string, progress int) {
	t.mu.Lock()
	t.Step = step
	t.Progress = progress
	t.mu.Unlock()
}

// finish 收尾（成功 / 失败 / 取消）。
// RUN-11：cancelling 状态下取消是否"成功"取决于副作用是否确认停止——
// 停止已确认（ErrTaskCanceled / context.Canceled / 正常结束）置 canceled；
// 断连、对账超时等未知终态置 error（「取消未确认」），不伪造已停止。
func (t *Task) finish(err error) {
	t.mu.Lock()
	stamp := time.Now().Format("15:04:05")
	if t.Status == "canceled" {
		t.mu.Unlock()
		return
	}
	if t.Status == "cancelling" {
		if err == nil || errors.Is(err, ErrTaskCanceled) || errors.Is(err, context_Canceled) {
			t.Status = "canceled"
			t.Logs = append(t.Logs, stamp+" 已取消")
			t.mu.Unlock()
			slog.Info("虚拟化任务已取消", "action", t.Action, "target", t.Target)
			return
		}
		t.Status = "error"
		t.Err = "取消未确认: " + err.Error()
		t.Logs = append(t.Logs, stamp+" 取消未确认: "+err.Error())
		t.mu.Unlock()
		slog.Warn("虚拟化任务取消未确认（副作用可能仍在执行）", "action", t.Action, "target", t.Target, "err", err)
		return
	}
	if err != nil {
		t.Status = "error"
		t.Err = err.Error()
		t.Logs = append(t.Logs, stamp+" 失败: "+err.Error())
	} else {
		t.Status = "done"
		t.Step = "完成"
		t.Progress = 100
	}
	t.mu.Unlock()
	if err != nil {
		slog.Warn("虚拟化任务失败", "action", t.Action, "target", t.Target, "err", err)
	} else {
		slog.Info("虚拟化任务完成", "action", t.Action, "target", t.Target)
	}
}

// cancelRequested 任务是否已被请求取消（cancelling 或已确认 canceled）。
func (t *Task) cancelRequested() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Status == "cancelling" || t.Status == "canceled"
}

// Cancel 请求取消：置 cancelling 并触发注册的 context 取消（杀本地子进程、
// 中断本地等待）。副作用何时真正停止由任务体经对账确认后 finish 收敛。
func (t *Task) Cancel() {
	t.mu.Lock()
	if t.Status == "running" {
		t.Status = "cancelling"
	}
	fn := t.cancel
	t.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// TaskManager 任务管理器（保留最近 keepTasks 个，按状态收敛）。
type TaskManager struct {
	mu    sync.Mutex
	seq   int
	tasks []*Task
}

const keepTasks = 30

// NewTaskManager 创建管理器。
func NewTaskManager() *TaskManager { return &TaskManager{} }

// Start 新起一个任务（注册取消函数），并裁剪历史。
func (m *TaskManager) Start(action, target string, cancel context_CancelFunc) *Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	t := &Task{
		ID: fmt.Sprintf("t%d", m.seq), Action: action, Target: target,
		Status: "running", Step: "准备", StartAt: time.Now(), Logs: []string{},
		cancel: cancel,
	}
	m.tasks = append(m.tasks, t)
	if len(m.tasks) > keepTasks {
		// 只裁剪已结束的（运行中的全保留），直到总数回到 keepTasks
		excess := len(m.tasks) - keepTasks
		trimmed := make([]*Task, 0, len(m.tasks)-excess)
		for _, x := range m.tasks {
			if excess > 0 && x.Status != "running" {
				excess--
				continue
			}
			trimmed = append(trimmed, x)
		}
		m.tasks = trimmed
	}
	return t
}

// Snapshot 任务视图（脱锁快照）。
func (t *Task) Snapshot() Task {
	t.mu.Lock()
	defer t.mu.Unlock()
	logs := make([]string, len(t.Logs))
	copy(logs, t.Logs)
	return Task{
		ID: t.ID, Action: t.Action, Target: t.Target, Status: t.Status, Step: t.Step,
		Progress: t.Progress, Logs: logs, Err: t.Err, StartAt: t.StartAt,
	}
}

// List 全部任务快照（新的在前）。
func (m *TaskManager) List() []Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Task, 0, len(m.tasks))
	for i := len(m.tasks) - 1; i >= 0; i-- {
		out = append(out, m.tasks[i].Snapshot())
	}
	return out
}

// Get 按 ID 取任务。
func (m *TaskManager) Get(id string) *Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// CancelTask 按 ID 取消。
func (m *TaskManager) CancelTask(id string) bool {
	t := m.Get(id)
	if t == nil {
		return false
	}
	t.Cancel()
	return true
}