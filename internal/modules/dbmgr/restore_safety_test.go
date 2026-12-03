package dbmgr

import (
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPostgresRestoreOfflineFailureContract(t *testing.T) {
	shell := "bash"
	if runtime.GOOS == "windows" {
		shell = "C:/Program Files/Git/bin/bash.exe"
	} else {
		var err error
		shell, err = exec.LookPath(shell)
		if err != nil {
			t.Skip("bash unavailable")
		}
	}
	for _, tc := range []struct {
		name    string
		corrupt bool
		exit    int
	}{
		{"valid-empty-target", false, 0}, {"existing-object-conflict", false, 3}, {"constraint-error", false, 3}, {"invalid-sql", false, 3}, {"damaged-gzip-trailer", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, "dump.sql.gz")
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			_, _ = gz.Write([]byte("CREATE TABLE example(id int);\n"))
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			data := buf.Bytes()
			if tc.corrupt {
				data = data[:len(data)-5]
			}
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			argsPath := filepath.Join(root, "args")
			dbPath := filepath.Join(root, "database")
			if err := os.WriteFile(dbPath, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			// No psql executable is run. The stub records the transaction/error flags and
			// models the client's documented nonzero result on SQL conflict/constraint error.
			stub := "psql() { printf '%s\\n' \"$@\" > " + shQuote(filepath.ToSlash(argsPath)) + "; "
			if tc.exit != 0 {
				stub += "return 3; }\n"
			} else {
				stub += "printf 'restored' > " + shQuote(filepath.ToSlash(dbPath)) + "; }\n"
			}
			script := stub + postgresRestoreScript(filepath.ToSlash(file), "127.0.0.1", 5432, "test-user", "x' ; false #", "disable", "db_name")
			scriptPath := filepath.Join(root, "restore.sh")
			if err := os.WriteFile(scriptPath, []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(shell, filepath.ToSlash(scriptPath))
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			wantFail := tc.corrupt || tc.exit != 0
			if wantFail != (err != nil) {
				t.Fatalf("err=%v output=%s", err, out)
			}
			args, readErr := os.ReadFile(argsPath)
			if tc.corrupt {
				if !os.IsNotExist(readErr) {
					t.Fatal("psql started before full gzip validation")
				}
			} else {
				if readErr != nil {
					t.Fatal(readErr)
				}
				for _, flag := range []string{"-X\n", "--set=ON_ERROR_STOP=1\n", "--single-transaction\n", "--file="} {
					if !strings.Contains(string(args), flag) {
						t.Fatalf("missing %s: %s", flag, args)
					}
				}
			}
			current, _ := os.ReadFile(dbPath)
			if wantFail && string(current) != "original" {
				t.Fatalf("failed restore changed data: %s", current)
			}
		})
	}
}
