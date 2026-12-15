//go:build windows
package main
import("bytes"; "crypto/rand"; "encoding/hex"; "encoding/json"; _ "embed"; "fmt"; "io"; "net"; "net/http"; "os"; "os/exec"; "path/filepath"; "strconv"; "strings"; "sync"; "sync/atomic"; "syscall"; "time"; "unsafe"; "wheelform/internal/updater"; "wheelform/internal/winlock")
//go:embed index.html
var page []byte
// Shared update feed: a per-app folder in Kisereyli's single public app-updates
// repo (same pattern as Carform Studio and Husk), not a dedicated releases repo.
// Overridable at build time via -ldflags '-X main.manifestURL=... -X main.assetPrefix=...'
// for testing against a fork, but already points at the real feed by default.
var manifestURL="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/latest.json"
var assetPrefix="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/"
var version="0.1.6"
// commit is set at build time via -ldflags '-X main.commit=<sha>'; it is not
// shown in the UI (no interface changes), only recorded alongside version in
// a small build-info file so a bug report can say exactly what was built.
var commit="unknown"
var u=syscall.NewLazyDLL("user32.dll")
var k32=syscall.NewLazyDLL("kernel32.dll")
var mb=u.NewProc("MessageBoxW")
var enum=u.NewProc("EnumWindows");var textW=u.NewProc("GetWindowTextW");var visible=u.NewProc("IsWindowVisible");var getStyle=u.NewProc("GetWindowLongW");var setStyle=u.NewProc("SetWindowLongW");var setPos=u.NewProc("SetWindowPos");var show=u.NewProc("ShowWindow");var zoom=u.NewProc("IsZoomed");var post=u.NewProc("PostMessageW");var cursor=u.NewProc("GetCursorPos");var isWindow=u.NewProc("IsWindow");var release=u.NewProc("ReleaseCapture")
var getWindowRect=u.NewProc("GetWindowRect")
var monitorFromWindow=u.NewProc("MonitorFromWindow")
var monitorFromPoint=u.NewProc("MonitorFromPoint")
var getMonitorInfo=u.NewProc("GetMonitorInfoW")
var setDpiAwareness=u.NewProc("SetProcessDpiAwarenessContext")
var hwnd atomic.Uintptr
var updateGuard updater.Guard
var client=updater.NewClient()
func dlg(s string,flags uintptr)uintptr{t,_:=syscall.UTF16PtrFromString(s);c,_:=syscall.UTF16PtrFromString("WheelForm Studio");r,_,_:=mb.Call(hwnd.Load(),uintptr(unsafe.Pointer(t)),uintptr(unsafe.Pointer(c)),flags|0x10000);return r}
func die(e error){dlg(e.Error(),0x10);os.Exit(1)}
func root()string{return filepath.Join(os.Getenv("LOCALAPPDATA"),"WheelForm Studio")}
func writeBuildInfo(){p:=filepath.Join(root(),"build-info.json");b,e:=json.MarshalIndent(map[string]string{"version":version,"commit":commit},"","  ");if e==nil{_=os.WriteFile(p,b,0644)}}
func browser()string{for _,r:=range []string{os.Getenv("ProgramFiles(x86)"),os.Getenv("ProgramFiles"),os.Getenv("LOCALAPPDATA")}{for _,p:=range []string{`Microsoft\Edge\Application\msedge.exe`,`Google\Chrome\Application\chrome.exe`}{f:=filepath.Join(r,p);if _,e:=os.Stat(f);e==nil{return f}}};return ""}
func findWindow()uintptr{var found uintptr;cb:=syscall.NewCallback(func(w,l uintptr)uintptr{v,_,_:=visible.Call(w);if v==0{return 1};b:=make([]uint16,512);textW.Call(w,uintptr(unsafe.Pointer(&b[0])),512);if strings.Contains(syscall.UTF16ToString(b),"WheelForm Studio | Kise Development"){found=w;return 0};return 1});enum.Call(cb,0);return found}

// borderless removes the title bar and system menu (GWL_STYLE is -16) but
// deliberately KEEPS WS_THICKFRAME (0x00040000) and the minimize/maximize
// box styles - stripping WS_THICKFRAME, as this used to, removes the OS's
// own edge/corner resize hit-testing along with the title bar, leaving a
// borderless window that can be dragged but never resized. Keeping it (with
// no WS_CAPTION to draw an actual title bar) is the standard way a
// borderless window stays resizable: Windows' and Chromium's own
// non-client handling still recognizes the frame's edges for sizing
// cursors/dragging, nothing is drawn for it since there's no caption to
// anchor a visible border to. This is the one change here that's genuinely
// unverifiable without seeing it rendered - flagged in the Windows testing
// checklist as the first thing to look at.
// The browser owns the visible HWND. Set its window icons from our embedded
// WF resource as well as using the matching page favicon. The handles remain
// valid for the lifetime of this launcher; shared icons need no destruction.
func applyWindowIcon(w uintptr) {
    module,_,_ := k32.NewProc("GetModuleHandleW").Call(0)
    if module == 0 { return }
    name,_ := syscall.UTF16PtrFromString("APP")
    load := u.NewProc("LoadImageW")
    send := u.NewProc("SendMessageTimeoutW")
    for _,v := range [][3]uintptr{{0,16,16},{1,32,32}} {
        icon,_,_ := load.Call(module,uintptr(unsafe.Pointer(name)),1,v[1],v[2],0x8000)
        if icon != 0 {
            var result uintptr
            send.Call(w,0x0080,v[0],icon,0x0002,1000,uintptr(unsafe.Pointer(&result)))
        }
    }
}
func borderless(w uintptr){// GWL_STYLE is -16.
 idx:=int32(-16);s,_,_:=getStyle.Call(w,uintptr(int64(idx)));s &^= 0x00C00000|0x00080000;setStyle.Call(w,uintptr(int64(idx)),s);setPos.Call(w,0,0,0,0,0,0x0020|0x0001|0x0002|0x0004);show.Call(w,3)}
func windowAction(a string){w:=hwnd.Load();if w==0{return};switch a{case "minimize":show.Call(w,6);case "maximize":z,_,_:=zoom.Call(w);if z!=0{show.Call(w,9)}else{show.Call(w,3)};case "closeWindow":post.Call(w,0x0010,0,0);case "drag":z,_,_:=zoom.Call(w);if z!=0{return};var p struct{X,Y int32};cursor.Call(uintptr(unsafe.Pointer(&p)));release.Call();post.Call(w,0x00A1,2,uintptr(uint32(uint16(p.X))|uint32(uint16(p.Y))<<16))}}

// --- Window size/position memory, minimum size, and multi-monitor handling ---
//
// We don't create Chrome's window ourselves (it's a separate process), so
// we can't intercept WM_GETMINMAXINFO or WM_NCCALCSIZE for it - those only
// work by handling messages inside the window's own message loop, which
// runs in Chrome's process, not ours. Minimum-size enforcement here is
// therefore done by periodically checking the window's actual rect (in the
// same poll loop that already watches for the window closing) and snapping
// it back up if it's ever smaller than minW x minH, rather than preventing
// the shrink in the first place. In practice a brief undersized flash
// during a fast resize, immediately corrected, is the expected behavior -
// genuinely confirming that needs to be seen on real Windows.

const minW, minH = 900, 620
const windowStateFile = "window-state.json"

type rect struct{ Left, Top, Right, Bottom int32 }
type monitorInfo struct {
	Size     uint32
	Monitor  rect
	WorkArea rect
	Flags    uint32
}
type winState struct{ X, Y, W, H int32 }

func windowStatePath() string { return filepath.Join(root(), windowStateFile) }

func loadWindowState() (winState, bool) {
	var s winState
	b, e := os.ReadFile(windowStatePath())
	if e != nil {
		return s, false
	}
	if e := json.Unmarshal(b, &s); e != nil {
		return s, false
	}
	if s.W < minW || s.H < minH {
		return s, false
	}
	return s, true
}

func saveWindowState(s winState) {
	b, e := json.Marshal(s)
	if e != nil {
		return
	}
	_ = os.WriteFile(windowStatePath(), b, 0644)
}

// workAreaForPoint returns the work area (screen minus taskbar) of whichever
// monitor contains (x,y), or ok=false if that can't be determined (e.g. on
// a Windows version where these procs are missing) - callers fall back to a
// sane default in that case rather than failing.
func workAreaForPoint(x, y int32) (rect, bool) {
	const monitorDefaultToNearest = 2
	pt := struct{ X, Y int32 }{x, y}
	h, _, _ := monitorFromPoint.Call(uintptr(uint32(pt.X))|uintptr(uint32(pt.Y))<<32, monitorDefaultToNearest)
	if h == 0 {
		return rect{}, false
	}
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	r, _, _ := getMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi)))
	if r == 0 {
		return rect{}, false
	}
	return mi.WorkArea, true
}

// clampToMonitor ensures a remembered window rect still lands on a
// currently-connected monitor (e.g. it was saved on a second monitor that
// has since been unplugged) rather than restoring it fully or mostly
// off-screen. It nudges the position to keep the window within the work
// area it's nearest to, leaving size untouched.
func clampToMonitor(s winState) winState {
	wa, ok := workAreaForPoint(s.X+s.W/2, s.Y+s.H/2)
	if !ok {
		return s
	}
	maxX := wa.Right - s.W
	maxY := wa.Bottom - s.H
	if s.X < wa.Left {
		s.X = wa.Left
	} else if maxX >= wa.Left && s.X > maxX {
		s.X = maxX
	}
	if s.Y < wa.Top {
		s.Y = wa.Top
	} else if maxY >= wa.Top && s.Y > maxY {
		s.Y = maxY
	}
	return s
}

// startupWindowState decides the size/position to launch Chrome with:
// the last remembered state (clamped to a currently-connected monitor) if
// one was saved and still meets the minimum size, otherwise a sane default
// centered on the monitor containing the cursor (a reasonable proxy for
// "the monitor the user is currently working on" at launch time, since
// there is no window yet to ask).
func startupWindowState() winState {
	if s, ok := loadWindowState(); ok {
		return clampToMonitor(s)
	}
	const defaultW, defaultH = 1360, 850
	var cx, cy int32 = 100, 100
	var pt struct{ X, Y int32 }
	if r, _, _ := cursor.Call(uintptr(unsafe.Pointer(&pt))); r != 0 {
		cx, cy = pt.X, pt.Y
	}
	if wa, ok := workAreaForPoint(cx, cy); ok {
		w, h := int32(defaultW), int32(defaultH)
		if waw := wa.Right - wa.Left; w > waw {
			w = waw
		}
		if wah := wa.Bottom - wa.Top; h > wah {
			h = wah
		}
		return winState{X: wa.Left + (wa.Right-wa.Left-w)/2, Y: wa.Top + (wa.Bottom-wa.Top-h)/2, W: w, H: h}
	}
	return winState{X: 100, Y: 100, W: defaultW, H: defaultH}
}

// currentWindowState reads the real current rect of our tracked window.
func currentWindowState(w uintptr) (winState, bool) {
	var r rect
	ok, _, _ := getWindowRect.Call(w, uintptr(unsafe.Pointer(&r)))
	if ok == 0 {
		return winState{}, false
	}
	return winState{X: r.Left, Y: r.Top, W: r.Right - r.Left, H: r.Bottom - r.Top}, true
}

// enforceMinSize snaps the window back up to at least minW x minH if it's
// currently smaller (see the package-level comment above for why this is
// poll-based rather than message-based). Returns the resulting state.
func enforceMinSize(w uintptr, s winState) winState {
	if s.W >= minW && s.H >= minH {
		return s
	}
	if s.W < minW {
		s.W = minW
	}
	if s.H < minH {
		s.H = minH
	}
	setPos.Call(w, 0, uintptr(int32(s.X)), uintptr(int32(s.Y)), uintptr(int32(s.W)), uintptr(int32(s.H)), 0x0004) // SWP_NOZORDER
	return s
}

// --- Job object: scoped, reliable cleanup of the browser process we own ---
//
// Our crash safety-net needs to kill the entire Chrome/Edge process tree we
// launched (the main process we start plus whatever subprocesses it spawns
// for rendering, GPU, etc.) if the window vanished without a clean exit -
// killing just the one PID we have a handle to isn't guaranteed to take the
// rest of the tree with it on Windows. A Job Object with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE guarantees the whole tree dies with
// the job, and - just as importantly for not affecting anything else the
// user is running - a job object is scoped to exactly the processes
// explicitly assigned to it. Our job is created fresh per launch and has
// only our one launched process (and, transitively, its own children)
// assigned to it, so closing/killing it cannot reach any other Chrome or
// Edge window the user has open under their own profile - those are a
// different process tree entirely, never assigned to this job.
func newKillOnCloseJob() (uintptr, error) {
	createJob := k32.NewProc("CreateJobObjectW")
	setJobInfo := k32.NewProc("SetInformationJobObject")
	h, _, callErr := createJob.Call(0, 0)
	if h == 0 {
		return 0, fmt.Errorf("could not create job object: %w", callErr)
	}
	// JOBOBJECT_EXTENDED_LIMIT_INFORMATION with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	// set in BasicLimitInformation.LimitFlags. Only the one field we need is
	// non-zero; the struct's exact Go layout matches the Win32 definition's
	// field order and sizes on amd64 (verified against the public MSDN
	// struct layout, not runtime-tested here).
	type ioCounters struct {
		ReadOperationCount, WriteOperationCount, OtherOperationCount                   uint64
		ReadTransferCount, WriteTransferCount, OtherTransferCount                      uint64
	}
	type basicLimits struct {
		PerProcessUserTimeLimit, PerJobUserTimeLimit int64
		LimitFlags                                   uint32
		MinimumWorkingSetSize, MaximumWorkingSetSize  uintptr
		ActiveProcessLimit                            uint32
		Affinity                                      uintptr
		PriorityClass                                 uint32
		SchedulingClass                               uint32
	}
	type extendedLimits struct {
		BasicLimitInformation basicLimits
		IoInfo                ioCounters
		ProcessMemoryLimit    uintptr
		JobMemoryLimit        uintptr
		PeakProcessMemoryUsed uintptr
		PeakJobMemoryUsed     uintptr
	}
	const jobObjectExtendedLimitInformation = 9
	const jobObjectLimitKillOnJobClose = 0x2000
	info := extendedLimits{BasicLimitInformation: basicLimits{LimitFlags: jobObjectLimitKillOnJobClose}}
	r, _, callErr := setJobInfo.Call(h, jobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if r == 0 {
		return 0, fmt.Errorf("could not configure job object: %w", callErr)
	}
	return h, nil
}

func assignToJob(job uintptr, pid int) error {
	assignJob := k32.NewProc("AssignProcessToJobObject")
	openProcess := k32.NewProc("OpenProcess")
	const processAllAccess = 0x1F0FFF
	ph, _, callErr := openProcess.Call(processAllAccess, 0, uintptr(pid))
	if ph == 0 {
		return fmt.Errorf("could not open launched process: %w", callErr)
	}
	defer syscall.CloseHandle(syscall.Handle(ph))
	r, _, callErr := assignJob.Call(job, ph)
	if r == 0 {
		return fmt.Errorf("could not assign process to job object: %w", callErr)
	}
	return nil
}

// checkUpdate is the one update code path the installed app uses; it and
// bootstrap/main.go both delegate the actual manifest fetch, version
// comparison, and verified download to internal/updater, so there is only
// one implementation of that logic to get right (previously duplicated).
// Updates are downloaded into memory and only launched after the editor
// closes. Automatic mode is enabled by default; disabling it cancels any
// staged update and manual checks then require confirmation.
var updateMu sync.Mutex
var autoUpdates = true
var updateGeneration uint64
var pending *stagedUpdate
var updateMessage = "Check for updates"
type stagedUpdate struct { manifest updater.Manifest; data []byte }

func loadUpdatePreference() {
    if b,e:=os.ReadFile(filepath.Join(root(),"auto-updates.json")); e==nil {
        var enabled bool
        if json.Unmarshal(b,&enabled)==nil { autoUpdates=enabled }
    }
}
func setAutoUpdates(enabled bool) {
    updateMu.Lock()
    defer updateMu.Unlock()
    autoUpdates=enabled
    updateGeneration++
    pending=nil
    updateMessage="Automatic updates enabled"
    if !enabled { updateMessage="Automatic updates disabled" }
    b,_:=json.Marshal(enabled)
    if e:=os.WriteFile(filepath.Join(root(),"auto-updates.json"),b,0600);e!=nil {
        updateMessage="Preference changed for this session only: "+e.Error()
    }
}
func updateStatus(w http.ResponseWriter) {
    updateMu.Lock()
    defer updateMu.Unlock()
    w.Header().Set("Content-Type","application/json")
    _=json.NewEncoder(w).Encode(map[string]any{"enabled":autoUpdates,"ready":pending!=nil,"message":updateMessage})
}
func updateStatusMessage(message string) {
    updateMu.Lock()
    updateMessage=message
    updateMu.Unlock()
}
func checkUpdate(manual bool) {
    if !updateGuard.TryEnter(){return}
    defer updateGuard.Exit()
    updateMu.Lock()
    enabled,generation:=autoUpdates,updateGeneration
    if !enabled&&!manual {updateMu.Unlock();return}
    updateMessage="Checking for approved updates..."
    updateMu.Unlock()
    res,e:=updater.Check(client,manifestURL,assetPrefix,version,updater.MaxInstallerBytes)
    if e!=nil {
        updateStatusMessage("Update check failed: "+e.Error())
        if manual{dlg("Update check failed: "+e.Error(),0x30)}
        return
    }
    if !res.Available {
        updateMu.Lock()
        pending=nil
        updateMessage="You're on the latest approved version."
        updateMu.Unlock()
        if manual{dlg("No newer stable release is available.",0x40)}
        return
    }
    m:=res.Manifest
    updateMu.Lock()
    if pending!=nil&&pending.manifest.Version==m.Version&&pending.manifest.SHA256==m.SHA256 {
        updateMessage="Version "+m.Version+" is ready. Installs when WheelForm closes."
        updateMu.Unlock()
        return
    }
    pending=nil
    updateMu.Unlock()
    if !enabled {
        prompt:="WheelForm "+m.Version+" is available. Download and install when you close the app?"
        if notes:=strings.TrimSpace(m.Notes);notes!="" {prompt+="\n\n"+notes}
        if dlg(prompt,0x24)!=6 {updateStatusMessage("Update declined.");return}
    }
    sha,e:=updater.ValidateManifest(m,assetPrefix,updater.MaxInstallerBytes)
    if e!=nil {updateStatusMessage("Update rejected: "+e.Error());return}
    updateStatusMessage("Downloading verified update "+m.Version+"...")
    b,e:=updater.Download(client,m.URL,sha,m.Size,updater.MaxInstallerBytes)
    if e!=nil {updateStatusMessage("Update download failed verification: "+e.Error());if manual{dlg("Update download failed verification. Nothing was installed.\n"+e.Error(),0x10)};return}
    updateMu.Lock()
    defer updateMu.Unlock()
    // A preference change during a download invalidates that request.
    if generation!=updateGeneration {return}
    pending=&stagedUpdate{manifest:m,data:b}
    updateMessage="Version "+m.Version+" is ready. Installs when WheelForm closes."
}
func applyStagedUpdate() {
    updateMu.Lock()
    p:=pending
    pending=nil
    updateMu.Unlock()
    if p==nil{return}
    // Stage only an already verified installer, after the editor has closed.
    // The installer waits for the runtime lock we hold until process exit.
    dir:=filepath.Join(root(),"Updates")
    if e:=os.MkdirAll(dir,0700);e!=nil{return}
    f,e:=os.CreateTemp(dir,"pending-*.exe")
    if e!=nil{return}
    path:=f.Name()
    _,e=f.Write(p.data)
    closeErr:=f.Close()
    if e!=nil||closeErr!=nil{_ = os.Remove(path);return}
    if e=exec.Command(path,"--auto-update").Start();e!=nil {
        _=os.Remove(path)
        _=os.WriteFile(filepath.Join(root(),"update-result.txt"),[]byte(e.Error()),0600)
    }
}
// Only clean our own old staged installers, never project files.
func cleanupOldUpdates() {
    dir:=filepath.Join(root(),"Updates")
    entries,_:=os.ReadDir(dir)
    for _,entry:=range entries {
        if entry.IsDir()||!strings.HasPrefix(entry.Name(),"pending-")||!strings.HasSuffix(entry.Name(),".exe"){continue}
        if info,e:=entry.Info();e==nil&&time.Since(info.ModTime())>48*time.Hour{_=os.Remove(filepath.Join(dir,entry.Name()))}
    }
}

func main(){
	if os.Getenv("LOCALAPPDATA")==""{die(fmt.Errorf("LOCALAPPDATA unavailable"))}
	// Per-monitor DPI awareness for OUR process. We don't own Chrome's
	// window, but we do read/write its rect (GetWindowRect/SetWindowPos) and
	// now do real cross-monitor math on those coordinates (window-state
	// save/restore, min-size enforcement, monitor clamping) - without this,
	// an unaware process can have those coordinates silently virtualized by
	// Windows to a different scale than Chrome (which is independently
	// DPI-aware) is actually using, which would make the saved/restored
	// position and size drift on a scaled display. Ignored if unavailable
	// (pre-1703 Windows); the rest of the app still works, just without the
	// same guarantee on a scaled multi-monitor setup.
	const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	setDpiAwareness.Call(perMonitorAwareV2)
	b:=browser();if b==""{die(fmt.Errorf("Microsoft Edge or Google Chrome is required."))};if w:=findWindow();w!=0{show.Call(w,9);return};if e:=os.MkdirAll(root(),0755);e!=nil{die(e)};lock,e:=winlock.Acquire(25*time.Second);if e!=nil{die(e)};defer syscall.CloseHandle(lock);loadUpdatePreference();cleanupOldUpdates();writeBuildInfo();listener,e:=net.Listen("tcp","127.0.0.1:0");if e!=nil{die(e)};token:=make([]byte,24);if _,e=rand.Read(token);e!=nil{die(e)};base:="/wf/"+hex.EncodeToString(token)+"/";host:=listener.Addr().String();mux:=http.NewServeMux();mux.HandleFunc(base,func(w http.ResponseWriter,r *http.Request){if r.Host!=host{http.Error(w,"Forbidden",403);return};w.Header().Set("Cache-Control","no-store");if r.URL.Path==base&&r.Method=="GET"{w.Header().Set("Content-Type","text/html; charset=utf-8");io.Copy(w,bytes.NewReader(bytes.ReplaceAll(page,[]byte("VERSION 0.1.6"),[]byte("VERSION "+version))));return};if r.Method=="GET"&&r.URL.Path==base+"update-status"{updateStatus(w);return};if r.Method=="POST"&&r.Header.Get("Origin")=="http://"+host&&strings.HasPrefix(r.URL.Path,base+"native/"){a:=strings.TrimPrefix(r.URL.Path,base+"native/");switch a{case "updates":go checkUpdate(true);case "autoUpdatesOn":setAutoUpdates(true);go checkUpdate(false);case "autoUpdatesOff":setAutoUpdates(false);default:windowAction(a)};w.WriteHeader(204);return};http.NotFound(w,r)});srv:=&http.Server{Handler:mux,ReadHeaderTimeout:5*time.Second};go srv.Serve(listener)

	ws:=startupWindowState()
	cmd:=exec.Command(b,"--app=http://"+host+base,"--user-data-dir="+filepath.Join(root(),"BrowserProfile"),"--no-first-run","--disable-features=msEdgeSidebarV2",
		"--window-size="+strconv.Itoa(int(ws.W))+","+strconv.Itoa(int(ws.H)),
		"--window-position="+strconv.Itoa(int(ws.X))+","+strconv.Itoa(int(ws.Y)))
	if e=cmd.Start();e!=nil{die(e)}

	job,jobErr:=newKillOnCloseJob()
	if jobErr==nil{
		if e:=assignToJob(job,cmd.Process.Pid);e!=nil{
			// Not fatal - fall back to killing just the one process we
			// launched in the crash-safety-net below, same as before this
			// job-object hardening existed.
			syscall.CloseHandle(syscall.Handle(job))
			job=0
		}
	}

	go cmd.Wait();for i:=0;i<120;i++{if w:=findWindow();w!=0{hwnd.Store(w);borderless(w);applyWindowIcon(w);break};time.Sleep(250*time.Millisecond)};if hwnd.Load()==0{die(fmt.Errorf("Could not locate WheelForm's desktop window."))}
	go func(){checkUpdate(false);ticker:=time.NewTicker(6*time.Hour);defer ticker.Stop();for range ticker.C{checkUpdate(false)}}()

	var lastSaved winState
	for{
		time.Sleep(400*time.Millisecond)
		w:=hwnd.Load()
		if v,_,_:=isWindow.Call(w);v==0{break}
		if cur,ok:=currentWindowState(w);ok{
			cur=enforceMinSize(w,cur)
			if cur!=lastSaved{saveWindowState(cur);lastSaved=cur}
		}
	}
	srv.Close()
	// Safety net: the normal path is the Edge/Chrome window closing on its
	// own once we've posted WM_CLOSE (via windowAction("closeWindow") or the
	// user clicking the close button), which lets cmd.Wait() reap it
	// normally. If the window instead disappeared because the browser
	// process crashed or was killed out from under us, hwnd becomes invalid
	// (IsWindow returns 0) without the process necessarily having exited, so
	// explicitly ask it (and, via the job object above when available, its
	// whole process tree) to stop rather than leaving something orphaned
	// behind. Harmless (and ignored) if it already exited on its own.
	if job!=0{
		terminateJob:=k32.NewProc("TerminateJobObject")
		terminateJob.Call(job,1)
		syscall.CloseHandle(syscall.Handle(job))
	}else if cmd.Process!=nil{
		_ = cmd.Process.Kill()
	}
	applyStagedUpdate()
}
