package appstore

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"

 "cnb.cool/hanyuxin/panel/internal/core"
 "github.com/gin-gonic/gin"
)

func TestScriptEnvironmentDataOnly(t *testing.T) {
 secret := " spaces '\" \\ $(touch should-not-exist) `false`\n{{other}} "
 env, err := scriptEnvironment([]string{"PATH=/bin", "PANEL_PARAM_SECRET=stale", "PANEL_INFO_FILE=stale", "BASH_ENV=bad", "ENV=bad"}, map[string]string{"secret": secret})
 if err != nil { t.Fatal(err) }
 if len(env) != 2 || env[1] != "PANEL_PARAM_SECRET="+secret { t.Fatalf("environment: %q", env) }
 for _, bad := range []string{"UPPER", "a-b", "a=b", "a\n", "", "1key"} {
  if _, err := scriptEnvironment(nil, map[string]string{bad:"v"}); err == nil { t.Fatalf("accepted %q", bad) }
 }
 if _, err := scriptEnvironment(nil, map[string]string{"key":"nul\x00value"}); err == nil { t.Fatal("accepted NUL") }
}

func TestScriptExecutionCredentialsAndCleanup(t *testing.T) {
 if _, err := exec.LookPath("bash"); err != nil { t.Skip("bash unavailable") }
 for _, fail := range []bool{false,true} {
  t.Run(map[bool]string{false:"success",true:"failure"}[fail],func(t *testing.T) {
   m := &Module{dataDir:t.TempDir()}
   secret := " UNIQUE-'\"\\-$(touch injected)-`false`\nsecond-secret-line {{other}} "
   infoRaw, _ := json.Marshal(map[string]string{"PASS":secret,"USER":"tester","URL":"http://localhost"})
   script := `#!/bin/bash
set -eu
printf '%s' "$PANEL_PARAM_INFO_JSON" > "$PANEL_INFO_FILE"
printf '%s\n' "$PANEL_PARAM_SECRET"
printf '%s\n' 'PANEL_INFO_PASS=old-synthetic-secret' 'debug old-synthetic-secret' '{{secret}}' 'safe diagnostic'
[ "$PANEL_PARAM_FAIL" = 0 ]
`
   p := map[string]string{"secret":secret,"info_json":string(infoRaw),"fail":"0"}
   if fail { p["fail"]="1" }
   _, info, err := m.installScript(&Template{Key:"test", Script:script},"example",p)
   if (err != nil) != fail { t.Fatalf("error = %v",err) }
   if !fail && info["PASS"] != secret { t.Fatalf("password changed: %q", info["PASS"]) }
   log, readErr := os.ReadFile(filepath.Join(m.scriptsDir(),"example.sh.log"))
   if readErr != nil { t.Fatal(readErr) }
   for _, leaked := range []string{secret,"second-secret-line", "old-synthetic-secret", "PANEL_INFO_PASS="} {
    if strings.Contains(string(log),leaked) || (err != nil && strings.Contains(err.Error(),leaked)) { t.Fatalf("secret in ordinary output: %q",log) }
   }
   if !strings.Contains(string(log),"safe diagnostic") || !strings.Contains(string(log),"{{secret}}") { t.Fatalf("source was substituted or diagnostics lost: %s",log) }
   entries,_ := os.ReadDir(m.scriptsDir())
   for _, entry := range entries { if entry.Name() != "example.sh.log" { t.Fatalf("private execution residue: %s",entry.Name()) } }
  })
 }
}

func TestScriptMetadataSnapshotAndTamper(t *testing.T) {
 m := &Module{dataDir:t.TempDir()}
 def := remoteApp{Key:"test-script", Name:"original", Kind:"script", Version:"1", Script:"printf 'snapshot-one\\n'", Params:[]Param{{Key:"value",Def:"one"}}}
 m.materializeScriptPkg(def,true)
 old,err := m.selectedScript(def)
 if err != nil { t.Fatal(err) }
 def.Name,def.Version,def.Params[0].Def = "new metadata","2","two"
 m.materializeScriptPkg(def,false)
 selection,err := m.selectedScript(def)
 if err != nil || selection == old { t.Fatalf("metadata did not refresh: %s %v",selection,err) }
 meta := readScriptMeta(m.scriptPkgDir(def.Key),def.Key)
 if meta.Title != def.Name || meta.Version != "2" || meta.Params[0].Def != "two" { t.Fatalf("stale metadata: %+v",meta) }
 snapshot,err := m.readScriptSnapshot(old)
 if err != nil || snapshot.Definition.Version != "1" || snapshot.Definition.Params[0].Def != "one" { t.Fatalf("old selection mutated: %+v %v",snapshot,err) }
 _,digest,_ := strings.Cut(old,"@")
 if err := os.WriteFile(filepath.Join(m.scriptPkgDir(def.Key),"snapshots",digest+".json"),[]byte("tampered"),0600); err != nil { t.Fatal(err) }
 if _,err := m.readScriptSnapshot(old); err == nil { t.Fatal("accepted tampered snapshot") }
 def.ScriptSHA256 = strings.Repeat("0",64)
 m.materializeScriptPkg(def,true)
 if _,err := m.selectedScript(def); err == nil { t.Fatal("published mismatched checksum") }
}

func TestScriptMutableURLNeverFetchedAtExecution(t *testing.T) {
 if _, err := exec.LookPath("bash"); err != nil { t.Skip("bash unavailable") }
 body := "printf 'verified-first\\n'"
 requests := 0
 srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){ requests++; _,_ = w.Write([]byte(body)) }))
 defer srv.Close()
 oldTransport := http.DefaultTransport
 http.DefaultTransport = srv.Client().Transport
 t.Cleanup(func(){http.DefaultTransport=oldTransport})
 m := &Module{dataDir:t.TempDir()}
 def := remoteApp{Key:"url-script", Name:"remote",Kind:"script",Script:srv.URL+"/install.sh"}
 m.materializeScriptPkg(def,true)
 selection,err := m.selectedScript(def)
 if err != nil { t.Fatal(err) }
 body = "printf 'unselected-new-code\\n'"
 m.materializeScriptPkg(def,true)
 current,err := m.selectedScript(def)
 if err != nil || selection == current { t.Fatalf("selection not content bound: %v",err) }
 count := requests
 tpl := remoteToTemplate(def)
 tpl.Params = append(tpl.Params,snapshotParam(current))
 _,_,err = m.installScript(tpl,"url-example",map[string]string{scriptSnapshotParam:selection})
 if err != nil { t.Fatal(err) }
 if requests != count { t.Fatal("installation fetched mutable URL") }
 log,_ := os.ReadFile(filepath.Join(m.scriptsDir(),"url-example.sh.log"))
 if !strings.Contains(string(log),"verified-first") || strings.Contains(string(log),"unselected-new-code") { t.Fatalf("wrong snapshot: %s",log) }
 if _,_,err := m.installScript(tpl,"missing-selection",nil); err == nil { t.Fatal("accepted missing snapshot") }
 if _,_,err := m.installScript(tpl,"wrong-selection",map[string]string{scriptSnapshotParam:"other@"+strings.Repeat("a",64)}); err == nil { t.Fatal("accepted other app snapshot") }
}

func TestScriptCatalogSelectionRoundTrip(t *testing.T) {
 dir:=t.TempDir()
 db,err:=core.OpenDB(dir)
 if err != nil {t.Fatal(err)}
 sqlDB,_:=db.DB(); t.Cleanup(func(){_ = sqlDB.Close()})
 m:=New(db,dir)
 def:=remoteApp{Key:"catalog-script",Name:"catalog",Kind:"script",Script:"printf 'catalog-snapshot\\n'"}
 m.saveSources([]AppSource{{ID:"local-test",Name:"test",Enabled:true,Cache:[]remoteApp{def}}})
 m.materializeScriptPkg(def,true)
 gin.SetMode(gin.TestMode)
 w:=httptest.NewRecorder(); c,_:=gin.CreateTestContext(w)
 // Avoid triggering asynchronous external refresh from the listing handler.
 m.lastRefresh.Store(1<<62)
 m.listTemplates(c)
 var response struct{Data []struct{Key string `json:"key"`; Params []Param `json:"params"`} `json:"data"`}
 if err:=json.Unmarshal(w.Body.Bytes(),&response);err!=nil {t.Fatal(err)}
 var token string
 for _,d:=range response.Data {if d.Key==def.Key {for _,p:=range d.Params {if p.Key==scriptSnapshotParam {token=p.Def}}}}
 if token=="" {t.Fatalf("listing lacks stable-key snapshot: %s",w.Body.String())}
 tpl:=m.findTemplate(def.Key)
 if tpl==nil {t.Fatal("listed template unavailable")}
 if _,_,err:=m.installScript(tpl,"round-trip",map[string]string{scriptSnapshotParam:token});err!=nil {t.Fatal(err)}
}
