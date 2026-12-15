//go:build windows

package main

import (
 "bytes"
 "compress/gzip"
 _ "embed"
 "encoding/base64"
 "encoding/binary"
 "fmt"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "syscall"
 "time"
 "unicode/utf16"
 "unsafe"
 "wheelform/internal/updater"
 "wheelform/internal/winlock"
)
//go:embed payload.gz
var payload []byte
const appName = "WheelForm Studio"
var version = "0.1.5"
const regKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\Kise.WheelFormStudio`
var mb = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
func dialog(text string, flags uintptr) int { t,_:=syscall.UTF16PtrFromString(text); c,_:=syscall.UTF16PtrFromString(appName+" Setup"); n,_,_:=mb.Call(0,uintptr(unsafe.Pointer(t)),uintptr(unsafe.Pointer(c)),flags|0x10000);return int(n) }
func fail(e error) { dialog("The operation could not be completed.\n\n"+e.Error(),0x10); os.Exit(1) }
func dir() (string,error) { p:=os.Getenv("LOCALAPPDATA");if p=="" {return "",fmt.Errorf("LOCALAPPDATA is unavailable")};return filepath.Join(p,"Programs",appName),nil }
func exe(dir string) string {return filepath.Join(dir,"WheelForm Studio.exe")}
func uninstaller(dir string) string {return filepath.Join(dir,"Uninstall.exe")}
func hidden(name string,args ...string) *exec.Cmd { c:=exec.Command(name,args...);c.SysProcAttr=&syscall.SysProcAttr{HideWindow:true,CreationFlags:0x08000000};return c }
func systemPath(parts ...string) string { root:=os.Getenv("SystemRoot");if root=="" {root=`C:\Windows`};return filepath.Join(append([]string{root,"System32"},parts...)...) }
func run(c *exec.Cmd) error { b,e:=c.CombinedOutput();if e!=nil {return fmt.Errorf("%s: %w %s",filepath.Base(c.Path),e,strings.TrimSpace(string(b)))};return nil }
func ps(script string) error { u:=utf16.Encode([]rune(script)); b:=make([]byte,len(u)*2);for i,v:=range u {binary.LittleEndian.PutUint16(b[i*2:],v)};return run(hidden(systemPath("WindowsPowerShell","v1.0","powershell.exe"),"-NoLogo","-NoProfile","-NonInteractive","-EncodedCommand",base64.StdEncoding.EncodeToString(b))) }
func literal(s string) string {return "'"+strings.ReplaceAll(s,"'","''")+"'"}
func shortcuts(d string,desktop,remove bool) error {
 script:=`$ErrorActionPreference='Stop'; $programs=[Environment]::GetFolderPath('Programs'); $desktop=[Environment]::GetFolderPath('DesktopDirectory'); $name='WheelForm Studio.lnk'; `
 if remove {script+=`foreach($p in @($programs,$desktop)){if($p){$f=Join-Path $p $name; if(Test-Path -LiteralPath $f){Remove-Item -LiteralPath $f -Force}}}`;return ps(script)}
 script+=`$paths=@($programs); `;if desktop {script+=`$paths+=$desktop; `};script+=`$shell=New-Object -ComObject WScript.Shell; foreach($p in $paths){if(!$p){throw 'Shortcut folder is unavailable'}; $s=$shell.CreateShortcut((Join-Path $p $name)); $s.TargetPath=`+literal(exe(d))+`; $s.WorkingDirectory=`+literal(d)+`; $s.Description='WheelForm Studio — Kise Development'; $s.Save()}; `;return ps(script)
}
func reg(name,typ,value string) error {return run(hidden(systemPath("reg.exe"),"add",regKey,"/v",name,"/t",typ,"/d",value,"/f"))}
func register(d string) error { for _,v:=range [][3]string{{"DisplayName","REG_SZ",appName},{"DisplayVersion","REG_SZ",version},{"Publisher","REG_SZ","Kise Development"},{"InstallLocation","REG_SZ",d},{"DisplayIcon","REG_SZ",exe(d)+",0"},{"UninstallString","REG_SZ",`"`+uninstaller(d)+`" --uninstall`},{"NoModify","REG_DWORD","1"},{"NoRepair","REG_DWORD","1"}} {if e:=reg(v[0],v[1],v[2]);e!=nil{return e}};return nil }
func put(path string,b []byte) error { f,e:=os.CreateTemp(filepath.Dir(path),".wf-*.tmp");if e!=nil{return e};n:=f.Name();defer os.Remove(n);if _,e=f.Write(b);e!=nil{f.Close();return e};if e=f.Close();e!=nil{return e};return os.Rename(n,path) }

// singleInstanceGuard takes a named Windows mutex so two copies of the
// installer can't run at once and race on writing the same files/registry
// keys. It returns an error (and does not hold the mutex) if another setup
// is already running; the caller should exit cleanly rather than proceed.
func singleInstanceGuard() error {
	const errAlreadyExists = 183 // ERROR_ALREADY_EXISTS
	createMutex := syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW")
	name, _ := syscall.UTF16PtrFromString(`Local\Kise.WheelFormStudio.Setup`)
	h, _, callErr := createMutex.Call(0, 1, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return fmt.Errorf("could not create setup lock: %w", callErr)
	}
	if errno, ok := callErr.(syscall.Errno); ok && errno == errAlreadyExists {
		return fmt.Errorf("another WheelForm Studio setup is already running")
	}
	// Intentionally leaked for the lifetime of the process: the mutex is
	// released automatically when this process exits, which is exactly
	// when we want the lock to end.
	return nil
}

// rollbackPartialInstall undoes whatever register/shortcuts steps may have
// completed before a later step in install() failed, so a failed install
// doesn't leave a half-registered application behind (registered in
// Installed Apps but with no working shortcut, or vice versa). It's
// best-effort: it logs nothing and swallows its own errors, since we're
// already in an error path and the original error is what matters to the
// user.
func rollbackPartialInstall(d string) {
	_ = shortcuts(d, false, true)
	_ = run(hidden(systemPath("reg.exe"), "delete", regKey, "/f"))
}

// readIfExists returns a file's current bytes and true, or nil and false if
// it doesn't exist yet (a fresh install rather than an upgrade) - used to
// snapshot whatever was previously installed before overwriting it.
func readIfExists(path string) ([]byte, bool) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, false
	}
	return b, true
}

// restoreOrRemove puts a file back to its previous content (an upgrade that
// failed partway through should leave the old, working version in place),
// or removes it entirely if there was no previous version (a fresh install
// that failed partway through should leave nothing behind, not a stray new
// binary with no registration or shortcut pointing at it). Best-effort,
// like rollbackPartialInstall.
func restoreOrRemove(path string, prev []byte, had bool) {
	if had {
		_ = put(path, prev)
	} else {
		_ = os.Remove(path)
	}
}

func install(d string) error {
	if e := singleInstanceGuard(); e != nil {
		return e
	}
	if dialog("Install WheelForm Studio "+version+" for this Windows user?\n\nLocation:\n"+d+"\n\nNo administrator access is required. Edge or Chrome is needed for the app window.",0x24)!=6{return nil};desktop:=dialog("Create a desktop shortcut as well as a Start menu shortcut?",0x24)==6
 z,e:=gzip.NewReader(bytes.NewReader(payload));if e!=nil{return e};b,e:=io.ReadAll(z);z.Close();if e!=nil{return e};me,e:=os.Executable();if e!=nil{return e};self,e:=os.ReadFile(me);if e!=nil{return e};if e=os.MkdirAll(d,0755);e!=nil{return e}

 // Snapshot whatever is currently installed (nothing, on a fresh install)
 // BEFORE overwriting it, so a failure anywhere below can genuinely
 // restore the previous working installation rather than just avoiding a
 // half-registered one.
 prevExe,hadPrevExe:=readIfExists(exe(d))
 prevUninstaller,hadPrevUninstaller:=readIfExists(uninstaller(d))
 restorePrevious:=func(){
  restoreOrRemove(exe(d),prevExe,hadPrevExe)
  restoreOrRemove(uninstaller(d),prevUninstaller,hadPrevUninstaller)
 }

 for i:=0;i<30;i++{e=put(exe(d),b);if e==nil{break};time.Sleep(250*time.Millisecond)};if e!=nil{return fmt.Errorf("Close WheelForm Studio and retry installation: %w",e)}
 if e=put(uninstaller(d),self);e!=nil{restorePrevious();return e}
 if e=register(d);e!=nil{rollbackPartialInstall(d);restorePrevious();return e}
 if e=shortcuts(d,desktop,false);e!=nil{rollbackPartialInstall(d);restorePrevious();return e}
 if dialog("WheelForm Studio "+version+" is installed.\n\nYou can open it from the Start menu and uninstall it in Settings > Apps > Installed apps.\n\nLaunch WheelForm Studio now?",0x24)==6 {if e=exec.Command(exe(d)).Start();e!=nil{return e}};return nil }
func uninstall(d string) error {if dialog("Uninstall WheelForm Studio?\n\nSaved projects, exports and the browser profile will be preserved.",0x24)!=6{return nil};me,e:=os.Executable();if e!=nil{return e};b,e:=os.ReadFile(me);if e!=nil{return e};tmp,e:=os.MkdirTemp("","WheelForm-Uninstall-");if e!=nil{return e};p:=filepath.Join(tmp,"remove.exe");if e=os.WriteFile(p,b,0755);e!=nil{return e};return exec.Command(p,"--remove-installed").Start() }
func remove(d string) error { // original uninstaller may still be closing
 for _,p:=range []string{exe(d),uninstaller(d)} {var e error;for i:=0;i<30;i++{e=os.Remove(p);if e==nil||os.IsNotExist(e){e=nil;break};time.Sleep(150*time.Millisecond)};if e!=nil{return fmt.Errorf("close WheelForm Studio and try uninstalling again: %w",e)}}
 if e:=shortcuts(d,false,true);e!=nil{return e};if e:=run(hidden(systemPath("reg.exe"),"delete",regKey,"/f"));e!=nil{return e};_ = os.Remove(d);dialog("WheelForm Studio has been uninstalled. Your saved projects, exports and browser profile were kept.",0x40);return nil }
// Silent updates only operate on an existing registered installation. No
// shortcut choices, launch prompts, or automatic restart. The editor and
// updater use the same runtime lock so we cannot replace a running app.
func installedVersion() (string,error) {
 b,e:=hidden(systemPath("reg.exe"),"query",regKey,"/v","DisplayVersion").CombinedOutput()
 if e!=nil{return "",fmt.Errorf("installed version unavailable: %w",e)}
 for _,line:=range strings.Split(string(b),"\n"){
  fields:=strings.Fields(line)
  if len(fields)==3&&fields[0]=="DisplayVersion"&&fields[1]=="REG_SZ"{return fields[2],nil}
 }
 return "",fmt.Errorf("installed version unavailable")
}
func autoUpgrade(d string) error {
 if e:=singleInstanceGuard();e!=nil{return e}
 lock,e:=winlock.Acquire(45*time.Second)
 if e!=nil{return e}
 defer syscall.CloseHandle(lock)
 current,e:=installedVersion()
 if e!=nil{return e}
 if !updater.Newer(version,current){return fmt.Errorf("refusing automatic update from %s to %s",current,version)}
 // Read both old files successfully before modifying either.
 oldApp,e:=os.ReadFile(exe(d));if e!=nil{return e}
 oldUninstall,e:=os.ReadFile(uninstaller(d));if e!=nil{return e}
 z,e:=gzip.NewReader(bytes.NewReader(payload));if e!=nil{return e}
 b,e:=io.ReadAll(z);z.Close();if e!=nil{return e}
 me,e:=os.Executable();if e!=nil{return e}
 self,e:=os.ReadFile(me);if e!=nil{return e}
 // Replace the uninstaller first, then the executable; both paths stay
 // identical to the existing shortcuts and registration. Roll back on
 // failure, including DisplayVersion. No project data is touched.
 if e=put(uninstaller(d),self);e!=nil{return e}
 if e=put(exe(d),b);e!=nil{
   if r:=put(uninstaller(d),oldUninstall);r!=nil{return fmt.Errorf("update failed: %v; uninstaller restore failed: %w",e,r)}
   return e
 }
 if e=reg("DisplayVersion","REG_SZ",version);e!=nil{
   a:=put(exe(d),oldApp);u:=put(uninstaller(d),oldUninstall);v:=reg("DisplayVersion","REG_SZ",current)
   if a!=nil||u!=nil||v!=nil{return fmt.Errorf("registration failed: %v; rollback errors: app=%v uninstaller=%v version=%v",e,a,u,v)}
   return e
 }
 return nil
}
func logAutoResult(e error){
 p:=filepath.Join(os.Getenv("LOCALAPPDATA"),appName,"update-result.txt")
 s:="Installed "+version+" automatically."
 if e!=nil{s="Automatic update failed: "+e.Error()}
 _=os.WriteFile(p,[]byte(s+"\n"),0600)
}
func main(){d,e:=dir();if e!=nil{fail(e)};arg:="";if len(os.Args)>1{arg=os.Args[1]};switch arg{case "--uninstall": e=uninstall(d);case "--remove-installed":e=remove(d);case "--auto-update":e=autoUpgrade(d);logAutoResult(e);if e!=nil{os.Exit(1)};return;case "":e=install(d);default:e=fmt.Errorf("unrecognized setup option")};if e!=nil{fail(e)}}
