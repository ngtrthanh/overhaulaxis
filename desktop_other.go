//go:build !windows
package main
import("net";"net/http";"log";"errors")
func desktopError(err error){log.Print(err)}
func runDesktop(server *http.Server,ln net.Listener,url,dataDir,logPath string,autoOpen bool)error{e:=server.Serve(ln);if errors.Is(e,http.ErrServerClosed){return nil};return e}
