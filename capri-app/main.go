//go:build windows

// Capri desktop app: runs this computer as the Capri agent ("the Pi"), opens a dedicated
// app window showing Capri's animated face and controls, and keeps a tray icon to reopen or quit.
package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

//go:embed tray.ico
var trayICO []byte

var (
	pageRe             = regexp.MustCompile(`http://127\.0\.0\.1:\d+/\?t=[0-9a-fA-F]+`)
	user32             = windows.NewLazySystemDLL("user32.dll")
	procMsgBox         = user32.NewProc("MessageBoxW")
	procEnumWin        = user32.NewProc("EnumWindows")
	procIsWinVisible   = user32.NewProc("IsWindowVisible")
	procGetWinText     = user32.NewProc("GetWindowTextW")
	procIsIconic       = user32.NewProc("IsIconic")
	procShowWindow     = user32.NewProc("ShowWindow")
	procSetForeground  = user32.NewProc("SetForegroundWindow")
)

const swRestore = 9

func msgBox(title, text string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	procMsgBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}

func findRoot() (root, py string, ok bool) {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		candidates = append(candidates, d, filepath.Dir(d))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, wd, filepath.Dir(wd))
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "capri-pi", "capri", "cli.py")); err != nil {
			continue
		}
		// an installed copy brings its own Python; a source folder uses its virtual environment
		for _, p := range []string{filepath.Join(c, "python", "python.exe"), filepath.Join(c, ".venv", "Scripts", "python.exe")} {
			if _, err := os.Stat(p); err == nil {
				return c, p, true
			}
		}
	}
	return "", "", false
}

func capriHome() string {
	if h := os.Getenv("CAPRI_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".capri")
}

func existingURL() string {
	c, err := net.DialTimeout("tcp", "127.0.0.1:8080", 250*time.Millisecond)
	if err != nil {
		return ""
	}
	c.Close()
	tok, err := os.ReadFile(filepath.Join(capriHome(), "web.token"))
	if err != nil || strings.TrimSpace(string(tok)) == "" {
		return ""
	}
	return "http://127.0.0.1:8080/?t=" + strings.TrimSpace(string(tok))
}

func findBrowserApp() string {
	pf86 := os.Getenv("ProgramFiles(x86)")
	pf := os.Getenv("ProgramFiles")
	local := os.Getenv("LOCALAPPDATA")
	for _, p := range []string{
		filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(local, "Google", "Chrome", "Application", "chrome.exe"),
	} {
		if p != "" {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// focusExistingWindow restores and focuses an already-open Capri app window if one is visible.
func focusExistingWindow() bool {
	var found windows.HWND
	cb := syscall.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		vis, _, _ := procIsWinVisible.Call(uintptr(hwnd))
		if vis == 0 {
			return 1
		}
		var buf [128]uint16
		n, _, _ := procGetWinText.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			title := windows.UTF16ToString(buf[:n])
			if title == "Capri" || strings.HasPrefix(title, "Capri -") {
				found = hwnd
				return 0
			}
		}
		return 1
	})
	procEnumWin.Call(cb, 0)
	if found == 0 {
		return false
	}
	iconic, _, _ := procIsIconic.Call(uintptr(found))
	if iconic != 0 {
		procShowWindow.Call(uintptr(found), swRestore)
	}
	procSetForeground.Call(uintptr(found))
	return true
}

func openAppWindow(rawURL string) {
	if focusExistingWindow() {
		return
	}
	if exe := findBrowserApp(); exe != "" {
		profile := filepath.Join(capriHome(), "app-profile")
		_ = os.MkdirAll(profile, 0o700)
		c := exec.Command(exe, "--app="+rawURL, "--user-data-dir="+profile, "--window-size=1120,820")
		if c.Start() == nil {
			go c.Wait()
			return
		}
	}
	c := exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	if c.Start() == nil {
		go c.Wait()
	}
}

// watchConnections listens to the local agent's SSE stream and brings up the Capri window
// whenever a new computer connects or asks to pair.
func watchConnections(rawURL string, quit <-chan struct{}) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return
	}
	tok := u.Query().Get("t")
	eventsURL := fmt.Sprintf("%s://%s/api/events", u.Scheme, u.Host)
	client := &http.Client{}
	seen := map[string]string{} // fp -> "pairing" | "paired"
	lastOpen := time.Now()

	for {
		select {
		case <-quit:
			return
		default:
		}
		req, err := http.NewRequest("GET", eventsURL, nil)
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := client.Do(req)
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			select {
			case <-quit:
				resp.Body.Close()
				return
			default:
			}
			line := sc.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var snap struct {
				Sessions []struct {
					FP      string `json:"fp"`
					Paired  bool   `json:"paired"`
					Pairing *struct {
						Code string `json:"code"`
						Mine bool   `json:"mine"`
					} `json:"pairing"`
				} `json:"sessions"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &snap) != nil {
				continue
			}
			active := map[string]bool{}
			needWindow := false
			for _, s := range snap.Sessions {
				active[s.FP] = true
				state := ""
				if s.Pairing != nil && s.Pairing.Code != "" && !s.Pairing.Mine {
					state = "pairing"
				} else if s.Paired {
					state = "paired"
				}
				if state != "" && seen[s.FP] != state {
					seen[s.FP] = state
					needWindow = true
				}
			}
			for fp := range seen {
				if !active[fp] {
					delete(seen, fp)
				}
			}
			if needWindow && time.Since(lastOpen) > 3*time.Second {
				lastOpen = time.Now()
				openAppWindow(rawURL)
			}
		}
		resp.Body.Close()
		time.Sleep(time.Second)
	}
}

// showHostApp opens the folder with the host app selected, ready to copy to a USB stick or a shared folder.
func showHostApp(root string) {
	p := filepath.Join(root, "dist", "capri-host-windows-amd64.exe")
	if _, err := os.Stat(p); err != nil {
		msgBox("Capri", "The host app has not been built yet. It belongs at "+p)
		return
	}
	// Explorer wants the path quoted after the comma, which Go's own argument quoting would not do.
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + p + `"`}
	if c.Start() == nil {
		go c.Wait()
	}
}

func startAgent(root, py string) (rawURL string, stop func(), err error) {
	home := capriHome()
	_ = os.MkdirAll(home, 0o700)
	logFile, _ := os.OpenFile(filepath.Join(home, "capri-app.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return "", nil, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return "", nil, err
	}

	cmd := exec.Command(py, "-m", "capri.cli", "serve", "--bind", "0.0.0.0", "--port", "47800")
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+filepath.Join(root, "capri-pi"),
		"PYTHONUTF8=1",
		"PYTHONNOUSERSITE=1", // nothing from the person's own Python gets mixed in
		"PYTHONUNBUFFERED=1",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	pr, pw, err := os.Pipe()
	if err != nil {
		windows.CloseHandle(job)
		return "", nil, err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		windows.CloseHandle(job)
		return "", nil, err
	}
	pw.Close()

	if ph, e := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); e == nil {
		_ = windows.AssignProcessToJobObject(job, ph)
		windows.CloseHandle(ph)
	}

	urlCh := make(chan string, 1)
	var lines []string
	var mu sync.Mutex
	done := make(chan error, 1)

	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			line := sc.Text()
			if logFile != nil {
				fmt.Fprintln(logFile, line)
			}
			mu.Lock()
			if len(lines) < 30 {
				lines = append(lines, line)
			}
			mu.Unlock()
			if m := pageRe.FindString(line); m != "" {
				select {
				case urlCh <- m:
				default:
				}
			}
		}
		pr.Close()
	}()

	go func() {
		err := cmd.Wait()
		if logFile != nil {
			logFile.Close()
		}
		done <- err
	}()

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			_ = windows.TerminateJobObject(job, 0)
			windows.CloseHandle(job)
			_ = cmd.Process.Kill()
		})
	}

	select {
	case u := <-urlCh:
		return u, cleanup, nil
	case e := <-done:
		cleanup()
		mu.Lock()
		tail := strings.Join(lines, "\n")
		mu.Unlock()
		return "", nil, fmt.Errorf("capri agent exited early (%v)\n%s", e, tail)
	case <-time.After(15 * time.Second):
		cleanup()
		return "", nil, fmt.Errorf("timed out waiting for Capri to start (see %s)", filepath.Join(home, "capri-app.log"))
	}
}

func main() {
	if u := existingURL(); u != "" {
		openAppWindow(u)
		return
	}
	root, py, ok := findRoot()
	if !ok {
		msgBox("Capri", "Capri's files are missing from the folder Capri.exe is in. Run CapriSetup.exe again.")
		os.Exit(1)
	}
	rawURL, stop, err := startAgent(root, py)
	if err != nil {
		msgBox("Capri could not start", err.Error())
		os.Exit(1)
	}
	defer stop()

	openAppWindow(rawURL)
	quit := make(chan struct{})
	go watchConnections(rawURL, quit)

	systray.Run(func() {
		systray.SetIcon(trayICO)
		systray.SetTooltip("Capri (listening on port 47800)")
		openItem := systray.AddMenuItem("Open Capri", "Show Capri's app window")
		hostItem := systray.AddMenuItem("Get the app for other computers", "Show the Capri host app, to copy to another computer")
		quitItem := systray.AddMenuItem("Quit Capri", "Stop Capri agent and exit")
		go func() {
			for {
				select {
				case <-openItem.ClickedCh:
					openAppWindow(rawURL)
				case <-hostItem.ClickedCh:
					showHostApp(root)
				case <-quitItem.ClickedCh:
					close(quit)
					systray.Quit()
					return
				}
			}
		}()
	}, func() {
		stop()
	})
}
