//go:build windows
package main
import("bytes"; "crypto/rand"; "encoding/hex"; "encoding/json"; _ "embed"; "fmt"; "io"; "net"; "net/http"; "os"; "os/exec"; "path/filepath"; "strings"; "sync/atomic"; "syscall"; "time"; "unsafe"; "wheelform/internal/updater")
//go:embed index.html
var page []byte
// Shared update feed: a per-app folder in Kisereyli's single public app-updates
// repo (same pattern as Carform Studio and Husk), not a dedicated releases repo.
// Overridable at build time via -ldflags '-X main.manifestURL=... -X main.assetPrefix=...'
// for testing against a fork, but already points at the real feed by default.
var manifestURL="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/latest.json"
var assetPrefix="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/"
var version="0.1.3"
// commit is set at build time via -ldflags '-X main.commit=<sha>'; it is not
// shown in the UI (no interface changes), only recorded alongside version in
// a small build-info file so a bug report can say exactly what was built.
var commit="unknown"
var u=syscall.NewLazyDLL("user32.dll")
var mb=u.NewProc("MessageBoxW")
var enum=u.NewProc("EnumWindows");var textW=u.NewProc("GetWindowTextW");var visible=u.NewProc("IsWindowVisible");var getStyle=u.NewProc("GetWindowLongW");var setStyle=u.NewProc("SetWindowLongW");var setPos=u.NewProc("SetWindowPos");var show=u.NewProc("ShowWindow");var zoom=u.NewProc("IsZoomed");var post=u.NewProc("PostMessageW");var cursor=u.NewProc("GetCursorPos");var isWindow=u.NewProc("IsWindow");var release=u.NewProc("ReleaseCapture")
var hwnd atomic.Uintptr
var updateGuard updater.Guard
var client=updater.NewClient()
func dlg(s string,flags uintptr)uintptr{t,_:=syscall.UTF16PtrFromString(s);c,_:=syscall.UTF16PtrFromString("WheelForm Studio");r,_,_:=mb.Call(hwnd.Load(),uintptr(unsafe.Pointer(t)),uintptr(unsafe.Pointer(c)),flags|0x10000);return r}
func die(e error){dlg(e.Error(),0x10);os.Exit(1)}
func root()string{return filepath.Join(os.Getenv("LOCALAPPDATA"),"WheelForm Studio")}
func writeBuildInfo(){p:=filepath.Join(root(),"build-info.json");b,e:=json.MarshalIndent(map[string]string{"version":version,"commit":commit},"","  ");if e==nil{_=os.WriteFile(p,b,0644)}}
func browser()string{for _,r:=range []string{os.Getenv("ProgramFiles(x86)"),os.Getenv("ProgramFiles"),os.Getenv("LOCALAPPDATA")}{for _,p:=range []string{`Microsoft\Edge\Application\msedge.exe`,`Google\Chrome\Application\chrome.exe`}{f:=filepath.Join(r,p);if _,e:=os.Stat(f);e==nil{return f}}};return ""}
func findWindow()uintptr{var found uintptr;cb:=syscall.NewCallback(func(w,l uintptr)uintptr{v,_,_:=visible.Call(w);if v==0{return 1};b:=make([]uint16,512);textW.Call(w,uintptr(unsafe.Pointer(&b[0])),512);if strings.Contains(syscall.UTF16ToString(b),"WheelForm Studio | Kise Development"){found=w;return 0};return 1});enum.Call(cb,0);return found}
func borderless(w uintptr){// GWL_STYLE is -16.
 idx:=int32(-16);s,_,_:=getStyle.Call(w,uintptr(int64(idx)));s &^= 0x00C00000|0x00080000|0x00040000|0x00020000|0x00010000;setStyle.Call(w,uintptr(int64(idx)),s);setPos.Call(w,0,0,0,0,0,0x0020|0x0001|0x0002|0x0004);show.Call(w,3)}
func windowAction(a string){w:=hwnd.Load();if w==0{return};switch a{case "minimize":show.Call(w,6);case "maximize":z,_,_:=zoom.Call(w);if z!=0{show.Call(w,9)}else{show.Call(w,3)};case "closeWindow":post.Call(w,0x0010,0,0);case "drag":z,_,_:=zoom.Call(w);if z!=0{return};var p struct{X,Y int32};cursor.Call(uintptr(unsafe.Pointer(&p)));release.Call();post.Call(w,0x00A1,2,uintptr(uint32(uint16(p.X))|uint32(uint16(p.Y))<<16))}}

// checkUpdate is the one update code path the installed app uses; it and
// bootstrap/main.go both delegate the actual manifest fetch, version
// comparison, and verified download to internal/updater, so there is only
// one implementation of that logic to get right (previously duplicated).
func checkUpdate(manual bool){
	if !updateGuard.TryEnter(){return} // another check (launch/periodic/manual) is already running
	defer updateGuard.Exit()
	res,e:=updater.Check(client,manifestURL,assetPrefix,version,updater.MaxInstallerBytes)
	if e!=nil{if manual{dlg("Update check failed: "+e.Error(),0x30)};return}
	if !res.Available{if manual{dlg("No newer stable release is available.",0x40)};return}
	m:=res.Manifest
	prompt:="WheelForm "+m.Version+" is available. Save your project before continuing.\n\nDownload and install it?"
	if notes:=strings.TrimSpace(m.Notes);notes!=""{prompt="WheelForm "+m.Version+" is available:\n\n"+notes+"\n\nSave your project before continuing. Download and install it?"}
	if dlg(prompt,0x24)!=6{return} // MB_YESNO|MB_ICONQUESTION; IDYES==6
	sha,e:=updater.ValidateManifest(m,assetPrefix,updater.MaxInstallerBytes)
	if e!=nil{dlg("Release is missing a verifiable Windows installer: "+e.Error(),0x30);return}
	b,e:=updater.Download(client,m.URL,sha,m.Size,updater.MaxInstallerBytes)
	if e!=nil{dlg("Update download failed verification. Nothing was installed.\n\n"+e.Error(),0x10);return}
	d,e:=os.MkdirTemp("","WheelForm-update-")
	if e!=nil{dlg(e.Error(),0x10);return}
	p:=filepath.Join(d,"WheelForm-Setup.exe")
	if e=os.WriteFile(p,b,0755);e!=nil{dlg(e.Error(),0x10);return}
	if e=exec.Command(p).Start();e!=nil{dlg(e.Error(),0x10);return}
	windowAction("closeWindow")
}

func main(){if os.Getenv("LOCALAPPDATA")==""{die(fmt.Errorf("LOCALAPPDATA unavailable"))};b:=browser();if b==""{die(fmt.Errorf("Microsoft Edge or Google Chrome is required."))};if w:=findWindow();w!=0{show.Call(w,9);return};if e:=os.MkdirAll(root(),0755);e!=nil{die(e)};writeBuildInfo();listener,e:=net.Listen("tcp","127.0.0.1:0");if e!=nil{die(e)};token:=make([]byte,24);if _,e=rand.Read(token);e!=nil{die(e)};base:="/wf/"+hex.EncodeToString(token)+"/";host:=listener.Addr().String();mux:=http.NewServeMux();mux.HandleFunc(base,func(w http.ResponseWriter,r *http.Request){if r.Host!=host{http.Error(w,"Forbidden",403);return};w.Header().Set("Cache-Control","no-store");if r.URL.Path==base&&r.Method=="GET"{w.Header().Set("Content-Type","text/html; charset=utf-8");io.Copy(w,bytes.NewReader(bytes.ReplaceAll(page,[]byte("VERSION 0.1.3"),[]byte("VERSION "+version))));return};if r.Method=="POST"&&r.Header.Get("Origin")=="http://"+host&&strings.HasPrefix(r.URL.Path,base+"native/"){a:=strings.TrimPrefix(r.URL.Path,base+"native/");if a=="updates"{go checkUpdate(true)}else{windowAction(a)};w.WriteHeader(204);return};http.NotFound(w,r)});srv:=&http.Server{Handler:mux,ReadHeaderTimeout:5*time.Second};go srv.Serve(listener);cmd:=exec.Command(b,"--app=http://"+host+base,"--user-data-dir="+filepath.Join(root(),"BrowserProfile"),"--no-first-run","--disable-features=msEdgeSidebarV2","--window-size=1360,850");if e=cmd.Start();e!=nil{die(e)};go cmd.Wait();for i:=0;i<120;i++{if w:=findWindow();w!=0{hwnd.Store(w);borderless(w);break};time.Sleep(250*time.Millisecond)};if hwnd.Load()==0{die(fmt.Errorf("Could not locate WheelForm's desktop window."))};go func(){checkUpdate(false);ticker:=time.NewTicker(6*time.Hour);defer ticker.Stop();for range ticker.C{checkUpdate(false)}}();for{time.Sleep(400*time.Millisecond);v,_,_:=isWindow.Call(hwnd.Load());if v==0{break}}
	srv.Close()
	// Safety net: the normal path is the Edge/Chrome window closing on its
	// own once we've posted WM_CLOSE (via windowAction("closeWindow") or the
	// user clicking the close button), which lets cmd.Wait() reap it
	// normally. If the window instead disappeared because the browser
	// process crashed or was killed out from under us, hwnd becomes invalid
	// (IsWindow returns 0) without the process necessarily having exited, so
	// explicitly ask it to stop rather than leaving an orphaned process with
	// no window behind. Harmless (and ignored) if it already exited on its
	// own.
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
