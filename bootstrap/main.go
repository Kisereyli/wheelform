//go:build windows
package main
import("crypto/sha256";"encoding/hex";"encoding/json";"fmt";"io";"net/http";"os";"os/exec";"path/filepath";"strconv";"strings";"syscall";"time";"unsafe")
// Shared update feed: a per-app folder in Kisereyli's single public app-updates
// repo (same pattern as Carform Studio and Husk), not a dedicated releases repo.
var manifestURL="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/latest.json"
var assetPrefix="https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/"
var mb=syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
func dlg(s string,flags uintptr)uintptr{t,_:=syscall.UTF16PtrFromString(s);c,_:=syscall.UTF16PtrFromString("WheelForm Studio Web Setup");r,_,_:=mb.Call(0,uintptr(unsafe.Pointer(t)),uintptr(unsafe.Pointer(c)),flags|0x10000);return r}
func die(e error){dlg(e.Error(),0x10);os.Exit(1)}
type latest struct{Version string `json:"version"`; SHA256 string `json:"sha256"`; URL string `json:"url"`; Notes string `json:"notes"`; Size int64 `json:"size"`}
var client=&http.Client{Timeout:45*time.Second,CheckRedirect:func(r *http.Request,via []*http.Request)error{if r.URL.Scheme!="https"||len(via)>8{return fmt.Errorf("unsafe redirect")};return nil}}
func semver(s string)([3]int,bool){var v [3]int;s=strings.TrimPrefix(s,"v");p:=strings.Split(s,".");if len(p)!=3{return v,false};for i,x:=range p{n,e:=strconv.Atoi(x);if e!=nil||n<0{return v,false};v[i]=n};return v,true}
func latestRelease()(latest,error){var l latest;req,_:=http.NewRequest("GET",manifestURL,nil);resp,e:=client.Do(req);if e!=nil{return l,e};defer resp.Body.Close();if resp.StatusCode!=200{return l,fmt.Errorf("update feed returned %d",resp.StatusCode)};e=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&l);return l,e}

func main(){l,e:=latestRelease();if e!=nil{die(e)};if _,ok:=semver(l.Version);!ok{die(fmt.Errorf("No stable release available"))};sha:=strings.ToLower(strings.TrimSpace(l.SHA256));if !strings.HasPrefix(l.URL,assetPrefix)||len(sha)!=64||(l.Size!=0&&(l.Size<=0||l.Size>200<<20)){die(fmt.Errorf("Release installer missing or not verifiable"))};if dlg("Download and install WheelForm Studio "+l.Version+" from the official update feed?",0x24)!=6{return};resp,e:=client.Get(l.URL);if e!=nil{die(e)};defer resp.Body.Close();limit:=l.Size;if limit<=0{limit=200<<20};b,e:=io.ReadAll(io.LimitReader(resp.Body,limit+1));h:=sha256.Sum256(b);if e!=nil||resp.StatusCode!=200||(l.Size!=0&&int64(len(b))!=l.Size)||hex.EncodeToString(h[:])!=sha{die(fmt.Errorf("Installer download failed verification"))};d,e:=os.MkdirTemp("","WheelForm-Setup-");if e!=nil{die(e)};defer os.RemoveAll(d);p:=filepath.Join(d,"WheelForm-Setup.exe");if e=os.WriteFile(p,b,0755);e!=nil{die(e)};if e=exec.Command(p).Run();e!=nil{die(e)}}
