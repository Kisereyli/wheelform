//go:build windows

// Package winlock serializes the running editor and its silent updater.
// The existence of a named mutex object is the lock, not thread ownership;
// this avoids Go goroutine/OS thread affinity concerns.
package winlock

import (
 "fmt"
 "syscall"
 "time"
 "unsafe"
)
func Acquire(timeout time.Duration)(syscall.Handle,error){
 name,_:=syscall.UTF16PtrFromString(`Local\Kise.WheelFormStudio.Runtime`)
 create:=syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW")
 deadline:=time.Now().Add(timeout)
 for {
  h,_,e:=create.Call(0,0,uintptr(unsafe.Pointer(name)))
  if h==0{return 0,fmt.Errorf("could not create WheelForm runtime lock: %w",e)}
  if e!=syscall.Errno(183){return syscall.Handle(h),nil}
  syscall.CloseHandle(syscall.Handle(h))
  if time.Now().After(deadline){return 0,fmt.Errorf("WheelForm is running or updating; try opening it again shortly")}
  time.Sleep(250*time.Millisecond)
 }
}
