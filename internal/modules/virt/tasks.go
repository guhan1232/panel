// tasks.go —— 异步任务与进度（docs/Virtualization-Plan.md §6.11）。
// 照漏洞修复任务（vulnscan/fix.go）的做法：内存状态加环形日志，保留最近若干个。
// 创建、安装、ISO 下载都走任务表，前端轮询进度；支持取消。
package virt

import (
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Task 一个长任务（内存态，面板重启丢失可接受——引擎侧操作不受影响）。
type Task struct {
	ID       string    `json:"id"`
	Action   string    `json:"action"` // install | uninstall | create | download | upload
	Target   string    `json:"target"` // 入口 kind / 实例名 / 镜像名
	Status   string    `json:"status"` // running | done | error | canceled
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
func (t *Task) finish(err error) {
	t.mu.Lock()
	if t.Status == "canceled" {
		t.mu.Unlock()
		return
	}
	if err != nil {
		t.Status = "error"
		t.Err = err.Error()
		t.Logs = append(t.Logs, time.Now().Format("15:04:05")+" 失败: "+err.Error())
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

// canceled 是否已被取消。
func (t *Task) canceled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Status == "canceled"
}

// Cancel 请求取消（context 取消由任务体自行传播）。
func (t *Task) Cancel() {
	t.mu.Lock()
	if t.Status == "running" {
		t.Status = "canceled"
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