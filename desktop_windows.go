//go:build windows

package main

import (
 "context"
 "errors"
 "fmt"
 "log"
 "net"
 "net/http"
 "runtime"
 "syscall"
 "time"
 "unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var shell32 = syscall.NewLazyDLL("shell32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var (
 registerClass = user32.NewProc("RegisterClassExW")
 createWindow = user32.NewProc("CreateWindowExW")
 defWindow = user32.NewProc("DefWindowProcW")
 destroyWindow = user32.NewProc("DestroyWindow")
 postQuit = user32.NewProc("PostQuitMessage")
 getMessage = user32.NewProc("GetMessageW")
 translateMessage = user32.NewProc("TranslateMessage")
 dispatchMessage = user32.NewProc("DispatchMessageW")
 postMessage = user32.NewProc("PostMessageW")
 loadIcon = user32.NewProc("LoadIconW")
 registerMessage = user32.NewProc("RegisterWindowMessageW")
 createMenu = user32.NewProc("CreatePopupMenu")
 appendMenu = user32.NewProc("AppendMenuW")
 destroyMenu = user32.NewProc("DestroyMenu")
 trackMenu = user32.NewProc("TrackPopupMenu")
 getCursorPos = user32.NewProc("GetCursorPos")
 foreground = user32.NewProc("SetForegroundWindow")
 messageBox = user32.NewProc("MessageBoxW")
 shellNotify = shell32.NewProc("Shell_NotifyIconW")
 shellExecute = shell32.NewProc("ShellExecuteW")
 moduleHandle = kernel32.NewProc("GetModuleHandleW")
)
const (
 wmDestroy = 0x0002
 wmClose = 0x0010
 wmTray = 0x8001
 wmServerError = 0x8002
 wmRightUp = 0x0205
 wmLeftUp = 0x0202
 wmLeftDouble = 0x0203
)
type winPoint struct { X,Y int32 }
type winMsg struct { Hwnd uintptr; Message uint32; WParam,LParam uintptr; Time uint32; Pt winPoint; Private uint32 }
type winClass struct {
 Size,Style uint32
 Proc uintptr
 ClassExtra,WindowExtra int32
 Instance,Icon,Cursor,Background uintptr
 MenuName,ClassName *uint16
 IconSmall uintptr
}
type notifyIcon struct {
 Size uint32
 Hwnd uintptr
 ID,Flags,Callback uint32
 Icon uintptr
 Tip [128]uint16
 State,StateMask uint32
 Info [256]uint16
 Version uint32
 InfoTitle [64]uint16
 InfoFlags uint32
 GUID [16]byte
 BalloonIcon uintptr
}
func wide(s string)*uint16 { p,_:=syscall.UTF16PtrFromString(s);return p }
func ptr(p *uint16)uintptr {return uintptr(unsafe.Pointer(p))}
func openDesktop(target string) {
 rc,_,_:=shellExecute.Call(0,ptr(wide("open")),ptr(wide(target)),0,0,1)
 if rc<=32 {log.Printf("ShellExecute failed (%d): %s",rc,target)}
}
func desktopError(err error) {
 log.Print(err)
 messageBox.Call(0,ptr(wide(err.Error())),ptr(wide("OverhaulAxis — Startup error")),0x10)
}
func runDesktop(server *http.Server,ln net.Listener,url,dataDir,logPath string,autoOpen bool) error {
 runtime.LockOSThread()
 defer runtime.UnlockOSThread()
 instance,_,_:=moduleHandle.Call(0)
 icon,_,_:=loadIcon.Call(0,32512)
 if icon==0 {return errors.New("load tray icon failed")}
 taskbar,_,_:=registerMessage.Call(ptr(wide("TaskbarCreated")))
 var nid notifyIcon
 serverErr:=make(chan error,1)
 showMenu:=func(hwnd uintptr) {
  menu,_,_:=createMenu.Call()
  if menu==0{return}
  defer destroyMenu.Call(menu)
  for i,label:=range []string{"Open OverhaulAxis","Legacy administration","Server health","Open data folder","Open log file"} {
   appendMenu.Call(menu,0,uintptr(i+1),ptr(wide(label)))
  }
  appendMenu.Call(menu,0x800,0,0)
  appendMenu.Call(menu,0,6,ptr(wide("Exit OverhaulAxis")))
  var p winPoint
  getCursorPos.Call(uintptr(unsafe.Pointer(&p)))
  foreground.Call(hwnd)
  cmd,_,_:=trackMenu.Call(menu,0x0100|0x0080|0x0002,uintptr(int64(p.X)),uintptr(int64(p.Y)),0,hwnd,0)
  postMessage.Call(hwnd,0,0,0)
  switch cmd {
  case 1:openDesktop(url)
  case 2:openDesktop(url+"legacy")
  case 3:openDesktop(url+"health")
  case 4:openDesktop(dataDir)
  case 5:openDesktop(logPath)
  case 6:destroyWindow.Call(hwnd)
  }
 }
 proc:=syscall.NewCallback(func(hwnd,msg,wparam,lparam uintptr)uintptr{
  if taskbar!=0&&msg==taskbar {shellNotify.Call(0,uintptr(unsafe.Pointer(&nid)));return 0}
  switch msg {
  case wmTray:
   switch lparam&0xffff {
   case wmRightUp:showMenu(hwnd)
   case wmLeftDouble:openDesktop(url)
   }
   return 0
  case wmClose,wmServerError:destroyWindow.Call(hwnd);return 0
  case wmDestroy:
   shellNotify.Call(2,uintptr(unsafe.Pointer(&nid)))
   postQuit.Call(0);return 0
  }
  ret,_,_:=defWindow.Call(hwnd,msg,wparam,lparam);return ret
 })
 className:=wide("OverhaulAxisTrayWindow")
 wc:=winClass{Proc:proc,Instance:instance,Icon:icon,ClassName:className,IconSmall:icon}
 wc.Size=uint32(unsafe.Sizeof(wc))
 atom,_,err:=registerClass.Call(uintptr(unsafe.Pointer(&wc)))
 if atom==0{return fmt.Errorf("register tray window: %v",err)}
 hwnd,_,err:=createWindow.Call(0,ptr(className),ptr(wide("OverhaulAxis")),0,0,0,0,0,0,0,instance,0)
 if hwnd==0{return fmt.Errorf("create tray window: %v",err)}
 nid=notifyIcon{Hwnd:hwnd,ID:1,Flags:1|2|4,Callback:wmTray,Icon:icon}
 nid.Size=uint32(unsafe.Sizeof(nid))
 tip,_:=syscall.UTF16FromString("OverhaulAxis — "+url)
 copy(nid.Tip[:127],tip)
 ok,_,err:=shellNotify.Call(0,uintptr(unsafe.Pointer(&nid)))
 if ok==0{destroyWindow.Call(hwnd);return fmt.Errorf("add tray icon: %v",err)}
 log.Printf("Tray ready at %s",url)
 go func(){
  e:=server.Serve(ln)
  if e!=nil&&!errors.Is(e,http.ErrServerClosed){serverErr<-e;postMessage.Call(hwnd,wmServerError,0,0)}
 }()
 if autoOpen{openDesktop(url)}
 var msg winMsg
 var loopErr error
 for {
  r,_,e:=getMessage.Call(uintptr(unsafe.Pointer(&msg)),0,0,0)
  if int32(r)==-1{loopErr=fmt.Errorf("tray message loop: %v",e);destroyWindow.Call(hwnd);break}
  if r==0{break}
  translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
  dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
 }
 ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
 defer cancel()
 if e:=server.Shutdown(ctx);e!=nil{server.Close();return fmt.Errorf("HTTP shutdown: %w",e)}
 select{case e:=<-serverErr:return e;default:}
 return loopErr
}
