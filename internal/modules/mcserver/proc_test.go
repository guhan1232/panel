package mcserver

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// The test executable doubles as a fake server, ignoring JVM arguments.
// It never launches Java, downloads a core, or touches a real MC instance.
func TestMain(m *testing.M) {
	if os.Getenv("PANEL_MC_TEST_PROCESS") == "1" {
		go func() { <-time.After(15 * time.Second); os.Exit(3) }()
		fmt.Println("fake server ready")
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			switch scanner.Text() {
			case "stop":
				fmt.Println("fake server saved")
				os.Exit(0)
			case "crash":
				os.Exit(2)
			default:
				fmt.Println(scanner.Text())
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func procTestModule(t *testing.T) (*Module, *McServer) {
	t.Helper()
	t.Setenv("PANEL_MC_TEST_PROCESS", "1")
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "mc.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&McServer{}, &core.Setting{}); err != nil {
		t.Fatal(err)
	}
	m := New(db, dir)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &McServer{Name: "fake", Kind: "java", JarFile: "unused.jar", JavaPath: exe, Dir: dir, Status: StatusStopped}
	if err := db.Create(s).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Shutdown(); m.StopAllForShutdown() })
	return m, s
}

func waitProc(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("process cleanup did not finish")
	}
}

func loadProcServer(t *testing.T, m *Module, id uint) McServer {
	t.Helper()
	var s McServer
	if err := m.db.First(&s, id).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStopWaitsForExitFinalization(t *testing.T) {
	m, s := procTestModule(t)
	if err := m.StartServer(s, "test"); err != nil {
		t.Fatal(err)
	}
	p, ok := m.procOf(s.ID)
	if !ok {
		t.Fatal("missing process")
	}
	if err := m.StopServer(s, "test"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	default:
		t.Fatal("stop returned before done")
	}
	if _, ok := m.procOf(s.ID); ok {
		t.Fatal("stopped process remains registered")
	}
	latest := loadProcServer(t, m, s.ID)
	if latest.Status != StatusStopped || latest.Pid != 0 || latest.LastExit != "手动停止" {
		t.Fatalf("state = %+v", latest)
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, "logs", "console.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[面板] 进程已退出") {
		t.Fatalf("missing exit line: %s", data)
	}
}

func TestStaleWatcherDoesNotClearReplacement(t *testing.T) {
	m, s := procTestModule(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, s.JavaPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	oldServer := *s
	old := &mcProc{srv: &oldServer, cmd: cmd, stdin: stdin, cancel: cancel, done: make(chan struct{})}
	// Model a late callback from an older generation without creating a second MC process.
	replacement := &mcProc{srv: s}
	m.mu.Lock()
	m.procs[s.ID] = replacement
	m.mu.Unlock()
	t.Cleanup(func() { m.mu.Lock(); delete(m.procs, s.ID); m.mu.Unlock() })
	if err := m.db.Model(&McServer{}).Where("id = ?", s.ID).Updates(map[string]any{"pid": 12345, "status": StatusRunning, "last_exit": "replacement"}).Error; err != nil {
		t.Fatal(err)
	}
	go m.watchExit(old)
	_, _ = stdin.Write([]byte("stop\n"))
	waitProc(t, old.done)
	if current, ok := m.procOf(s.ID); !ok || current != replacement {
		t.Error("old watcher removed replacement")
	}
	latest := loadProcServer(t, m, s.ID)
	if latest.Pid != 12345 || latest.Status != StatusRunning || latest.LastExit != "replacement" {
		t.Errorf("old watcher changed replacement state: %+v", latest)
	}
}

func TestShutdownRejectsStart(t *testing.T) {
	m, s := procTestModule(t)
	m.Shutdown()
	if err := m.StartServer(s, "test"); err == nil {
		t.Fatal("start accepted after shutdown")
	}
}

func TestStartFailureAllowsRetry(t *testing.T) {
	m, s := procTestModule(t)
	if err := m.db.Model(&McServer{}).Where("id = ?", s.ID).Update("java_path", s.Dir).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.StartServer(s, "test"); err == nil {
		t.Fatal("invalid command started")
	}
	if _, ok := m.procOf(s.ID); ok {
		t.Fatal("failed start left registration")
	}
	if err := m.db.Model(&McServer{}).Where("id = ?", s.ID).Update("java_path", s.JavaPath).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.StartServer(s, "test retry"); err != nil {
		t.Fatal(err)
	}
	if err := m.StopServer(s, "test"); err != nil {
		t.Fatal(err)
	}
}
