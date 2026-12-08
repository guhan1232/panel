package cron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testModule(t *testing.T) *Module {
	t.Helper()
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "cron.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&Task{}, &TaskLog{}); err != nil {
		t.Fatal(err)
	}
	return New(db, dir, nil)
}

func taskRequest(m *Module, method, path string) *httptest.ResponseRecorder {
	r := gin.New()
	m.Register(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func taskCode(w *httptest.ResponseRecorder) int {
	var body struct { Code int `json:"code"` }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil { return -1 }
	return body.Code
}

func awaitRun(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("task did not finish")
	}
}

// Each request is a cancellable, isolated stand-in for a long-running task.
// Cleanup releases even the handles lost by the old implementation.
func blockedTask(t *testing.T, m *Module, concurrent bool) (Task, <-chan chan struct{}) {
	t.Helper()
	started := make(chan chan struct{}, 4)
	cleanup := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		release := make(chan struct{})
		started <- release
		select {
		case <-release:
		case <-cleanup:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(cleanup) })
	params, _ := json.Marshal(visitParams{URL: server.URL})
	task := Task{Name: "blocked", Type: "visit_url", Params: string(params), Concurrent: concurrent, Enabled: true}
	if err := m.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	return task, started
}

func startRun(t *testing.T, m *Module, id uint, started <-chan chan struct{}) (<-chan struct{}, chan struct{}) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); m.run(id, "manual") }()
	// Registered before the HTTP request starts. Always wait for database cleanup.
	t.Cleanup(func() { awaitRun(t, done) })
	select {
	case release := <-started:
		return done, release
	case <-time.After(3 * time.Second):
		t.Fatal("task did not start")
	}
	return nil, nil
}

func TestUnlimitedTaskCanStop(t *testing.T) {
	m := testModule(t)
	task, started := blockedTask(t, m, false)
	done, release := startRun(t, m, task.ID, started)
	t.Cleanup(func() { close(release) })
	w := taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d/running", task.ID))
	if taskCode(w) != 0 {
		t.Fatalf("stop: %d %s", w.Code, w.Body.String())
	}
	awaitRun(t, done)
	var log TaskLog
	if err := m.db.First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.Status != "stopped" {
		t.Fatalf("status = %s", log.Status)
	}
}

func TestConcurrentRunsRetainOtherHandle(t *testing.T) {
	for _, first := range []int{0, 1} {
		t.Run(fmt.Sprintf("finish_%d_first", first), func(t *testing.T) {
			m := testModule(t)
			task, started := blockedTask(t, m, true)
			done0, release0 := startRun(t, m, task.ID, started)
			t.Cleanup(func() {
				select {
				case <-done0:
				default:
					close(release0)
				}
			})
			done1, release1 := startRun(t, m, task.ID, started)
			t.Cleanup(func() {
				select {
				case <-done1:
				default:
					close(release1)
				}
			})
			dones := []<-chan struct{}{done0, done1}
			releases := []chan struct{}{release0, release1}
			close(releases[first])
			awaitRun(t, dones[first])
			w := taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d", task.ID))
			if taskCode(w) != http.StatusBadRequest {
				t.Fatalf("delete running task: %d %s", w.Code, w.Body.String())
			}
			w = taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d/running", task.ID))
			if taskCode(w) != 0 {
				t.Fatalf("stop remaining: %d %s", w.Code, w.Body.String())
			}
			awaitRun(t, dones[1-first])
			var logs []TaskLog
			m.db.Order("id").Find(&logs)
			if len(logs) != 2 || logs[first].Status != "success" || logs[1-first].Status != "stopped" {
				t.Fatalf("logs = %+v", logs)
			}
			w = taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d", task.ID))
			if taskCode(w) != 0 {
				t.Fatalf("delete finished task: %d", w.Code)
			}
		})
	}
}

func TestStopCancelsAllConcurrentRuns(t *testing.T) {
	m := testModule(t)
	task, started := blockedTask(t, m, true)
	done0, release0 := startRun(t, m, task.ID, started)
	t.Cleanup(func() { close(release0) })
	done1, release1 := startRun(t, m, task.ID, started)
	t.Cleanup(func() { close(release1) })
	w := taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d/running", task.ID))
	if taskCode(w) != 0 {
		t.Fatalf("stop all: %d", w.Code)
	}
	awaitRun(t, done0)
	awaitRun(t, done1)
	var count int64
	m.db.Model(&TaskLog{}).Where("status = ?", "stopped").Count(&count)
	if count != 2 {
		t.Fatalf("stopped logs = %d", count)
	}
}

func TestNonConcurrentRunIsSkipped(t *testing.T) {
	m := testModule(t)
	task, started := blockedTask(t, m, false)
	done, release := startRun(t, m, task.ID, started)
	t.Cleanup(func() { close(release) })
	m.run(task.ID, "cron")
	if !m.isRunning(task.ID) { t.Fatal("running instance was lost") }
	w := taskRequest(m, http.MethodPost, fmt.Sprintf("/tasks/%d/run", task.ID))
	if taskCode(w) != 400 { t.Fatalf("manual run was accepted: %s", w.Body) }
	var count int64
	m.db.Model(&TaskLog{}).Where("status = ?", "skipped").Count(&count)
	if count != 1 { t.Fatalf("skipped = %d", count) }
	taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d/running", task.ID))
	awaitRun(t, done)
	if m.isRunning(task.ID) { t.Fatal("finished instance remains registered") }
}

func TestTaskTimeoutStillApplies(t *testing.T) {
	m := testModule(t)
	task, started := blockedTask(t, m, false)
	if err := m.db.Model(&task).Update("timeout_sec", 1).Error; err != nil { t.Fatal(err) }
	done, release := startRun(t, m, task.ID, started)
	t.Cleanup(func() { close(release) })
	awaitRun(t, done)
	var log TaskLog
	if err := m.db.First(&log).Error; err != nil { t.Fatal(err) }
	if log.Status != "timeout" { t.Fatalf("status = %s", log.Status) }
}

func TestRunLogFailureDoesNotExecute(t *testing.T) {
	m := testModule(t)
	calls := 0
	m.nodeExec = func(context.Context, uint, string, int) (string, int, error) { calls++; return "", 0, nil }
	task := Task{Name: "log-failure", Type: "shell", NodeID: 1}
	if err := m.db.Create(&task).Error; err != nil { t.Fatal(err) }
	const callback = "test:fail-log"
	if err := m.db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*TaskLog); ok { tx.AddError(errors.New("injected log insert failure")) }
	}); err != nil { t.Fatal(err) }
	m.run(task.ID, "manual")
	if calls != 0 || m.isRunning(task.ID) { t.Fatal("failed admission executed or leaked a handle") }
	if err := m.db.Callback().Create().Remove(callback); err != nil { t.Fatal(err) }
	m.run(task.ID, "manual")
	if calls != 1 || m.isRunning(task.ID) { t.Fatal("retry did not execute and clean up") }
}

func TestDeleteCannotPassRunAdmission(t *testing.T) {
	m := testModule(t)
	task, started := blockedTask(t, m, false)
	queried, resume := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(resume) })
	var once sync.Once
	if err := m.db.Callback().Query().After("gorm:query").Register("test:pause-admission", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*Task); ok {
			once.Do(func() { close(queried); <-resume })
		}
	}); err != nil { t.Fatal(err) }
	done := make(chan struct{})
	go func() { defer close(done); m.run(task.ID, "manual") }()
	t.Cleanup(func() { awaitRun(t, done) })
	t.Cleanup(unblock)
	awaitRun(t, queried)
	removed := make(chan *httptest.ResponseRecorder, 1)
	go func() { removed <- taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d", task.ID)) }()
	unblock()
	select {
	case release := <-started: t.Cleanup(func() { close(release) })
	case <-time.After(3*time.Second): t.Fatal("admitted task did not start")
	}
	select {
	case w := <-removed:
		if taskCode(w) != 400 { t.Fatalf("delete passed admission: %s", w.Body) }
	case <-time.After(3*time.Second): t.Fatal("delete deadlocked")
	}
	taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d/running", task.ID))
	awaitRun(t, done)
	w := taskRequest(m, http.MethodDelete, fmt.Sprintf("/tasks/%d", task.ID))
	if taskCode(w) != 0 { t.Fatalf("delete after completion: %s", w.Body) }
	m.run(task.ID, "manual")
	var logs int64
	m.db.Model(&TaskLog{}).Count(&logs)
	if logs != 0 { t.Fatal("deleted task ran again") }
}

