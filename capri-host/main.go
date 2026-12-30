// Capri host: the companion app for a computer that lends its CPU or GPU to Capri.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

func openBrowser(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	if c.Start() == nil {
		go c.Wait()
	}
}

func main() {
	base, _ := os.UserConfigDir()
	dir := flag.String("data", filepath.Join(base, "capri-host"), "folder for the device key, settings and audit log")
	port := flag.Int("ui-port", 0, "port for the local consent page (0 picks a free one)")
	noTray := flag.Bool("no-tray", false, "run without a tray icon")
	noOpen := flag.Bool("no-open", false, "do not open the consent page automatically")
	noMDNS := flag.Bool("no-mdns", false, "do not look for Capri on the local network")
	verify := flag.Bool("verify-audit", false, "check that the audit log has not been altered, then exit")
	version := flag.Bool("version", false, "print the version, then exit")
	gate := flag.String("gateway", "", "used by Capri itself: pass connections from its Tailscale network to this address")
	flag.Parse()
	if *version {
		fmt.Println("capri-host", Version, runtime.GOOS+"/"+runtime.GOARCH, "tray:", hasTray)
		return
	}
	if *verify {
		n, err := VerifyAudit(filepath.Join(*dir, "audit.jsonl"))
		if err != nil {
			fmt.Println("PROBLEM:", err)
			os.Exit(1)
		}
		fmt.Println("OK:", n, "entries, none altered")
		return
	}
	if *gate != "" {
		if err := gateway(*dir, *gate); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	a, err := NewApp(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Capri host could not start:", err)
		os.Exit(1)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	w, err := startWeb(a, *port, cancel)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Capri host could not open its page:", err)
		os.Exit(1)
	}
	fmt.Println("Capri host is running. Consent page:", w.URL())
	if !*noOpen {
		a.attention = func() { openBrowser(w.URL()) }
		openBrowser(w.URL())
	}
	a.startTail()
	go a.dialAway(ctx)
	go a.discover(ctx, !*noMDNS)
	if hasTray && !*noTray {
		runTray(ctx, a, w)
	} else {
		<-ctx.Done()
	}
	cancel()
	a.killSwitch()
	a.audit.Log("app.stop", nil, "Capri host closed.")
	time.Sleep(100 * time.Millisecond)
	sweep(a.engine)
}
