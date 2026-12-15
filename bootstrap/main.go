//go:build windows
package main
import("fmt";"os";"os/exec";"path/filepath";"syscall";"unsafe";"wheelform/internal/updater")
// Shared update feed: a per-app folder in Kisereyli's single public app-updates
// repo (same pattern as Carform Studio and Husk), not a dedicated releases repo.
var manifestURL="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/latest.json"
var assetPrefix="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/"
var mb=syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
func dlg(s string,flags uintptr)uintptr{t,_:=syscall.UTF16PtrFromString(s);c,_:=syscall.UTF16PtrFromString("WheelForm Studio Web Setup");r,_,_:=mb.Call(0,uintptr(unsafe.Pointer(t)),uintptr(unsafe.Pointer(c)),flags|0x10000);return r}
func die(e error){dlg(e.Error(),0x10);os.Exit(1)}

// The web installer has no prior version to compare against - it always
// wants whatever the feed currently calls the latest stable release - so
// it calls the shared fetch/validate/download steps directly instead of
// going through updater.Check (which exists to answer "is X newer than my
// current version", and the bootstrap has no "current version").
func main(){
	client:=updater.NewClient()
	m,e:=updater.FetchManifest(client,manifestURL)
	if e!=nil{die(fmt.Errorf("could not reach the update feed: %w",e))}
	if _,ok:=updater.Semver(m.Version);!ok{die(fmt.Errorf("no stable release is currently available"))}
	sha,e:=updater.ValidateManifest(m,assetPrefix,updater.MaxInstallerBytes)
	if e!=nil{die(fmt.Errorf("release installer missing or not verifiable: %w",e))}
	if dlg("Download and install WheelForm Studio "+m.Version+" from the official update feed?",0x24)!=6{return}
	b,e:=updater.Download(client,m.URL,sha,m.Size,updater.MaxInstallerBytes)
	if e!=nil{die(fmt.Errorf("installer download failed verification: %w",e))}
	d,e:=os.MkdirTemp("","WheelForm-Setup-")
	if e!=nil{die(e)}
	defer os.RemoveAll(d)
	p:=filepath.Join(d,"WheelForm-Setup.exe")
	if e=os.WriteFile(p,b,0755);e!=nil{die(e)}
	if e=exec.Command(p).Run();e!=nil{die(e)}
}
