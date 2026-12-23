package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"mayoi/locales"
)

// Mayoi checks for a new version itself, every updateInterval, and shows
// it in the status bar, the app menu and the welcome page rather than in
// the updater's window, which opens when one of them is clicked.
const (
	updateInterval = time.Hour
	// updateFirstWait is how long after the launch, or after the computer
	// wakes, the next check waits, for the network to come up.
	updateFirstWait = 10 * time.Second
	// updateTimeout gives up on a check that hangs.
	updateTimeout = time.Minute
)

// startUpdates checks for updates from now on, in builds that can update
// themselves.
func (m *mayoi) startUpdates() {
	if !mygo.Updater.Enabled() {
		return
	}
	// Skip This Version in the updater's window hides the version.
	updater.OnChange(func() { m.setUpdate(m.updateFound) })
	wake := make(chan struct{}, 1)
	mygo.Power.OnResume(func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	go func() {
		defer recoverCrash()
		timer := time.NewTimer(updateFirstWait)
		for {
			select {
			case <-timer.C:
				m.checkUpdate()
				timer.Reset(updateInterval)
			case <-wake:
				// Timers stop while the computer sleeps.
				timer.Reset(updateFirstWait)
			}
		}
	}()
}

// checkUpdate asks for the newest version. A check that fails keeps what
// the last one found, and the next tries again.
func (m *mayoi) checkUpdate() {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return
	}
	version := ""
	if up != nil {
		version = up.Version
	}
	mygo.RunOnMain(func() { m.setUpdate(version) })
}

// setUpdate keeps the version a check found, "" for none, and shows it
// anew where it shows, unless it was skipped.
func (m *mayoi) setUpdate(found string) {
	m.updateFound = found
	shown := found
	if shown != "" && shown == skippedVersion() {
		shown = ""
	}
	if shown == m.update {
		return
	}
	m.update = shown
	for _, w := range m.wins {
		w.a.invalidate()
	}
	m.refreshMenu()
	if shown != "" && customUpdateScript() != "" {
		m.startCustomBuild(shown)
	}
}

// skippedVersion is the version Skip This Version skipped, which the
// updater keeps in updater.json beside the settings.
func skippedVersion() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, "updater.json"))
	if err != nil {
		return ""
	}
	var st struct {
		SkippedVersion string `json:"skippedVersion"`
	}
	_ = json.Unmarshal(data, &st) // a damaged file skips nothing
	return st.SkippedVersion
}

// offerNativeBuild tells, at each launch of the Intel build on a Mac with
// Apple Silicon, that Rosetta runs it slower and crashes it at times, with
// the download of the Apple Silicon build, which updates install too
// (mygo.Updater.Check).
func (m *mayoi) offerNativeBuild(h *desktop) {
	if !mygo.App.IsTranslated() {
		return
	}
	h.do(func() {
		h.a.tell(note{message: locales.NoteIntelBuild(), label: locales.DownloadButton(), action: func() {
			h.a.services.OpenURL(nativeBuildURL)
		}})
	})
}

// nativeBuildURL is where the Apple Silicon build downloads from.
const nativeBuildURL = repoURL + "/releases/latest"

// The host's side of updates.

const defaultCustomRepoDir = "/Volumes/Storage/Apps/Mayoi"

func customRepoDir() string {
	if dir := os.Getenv("MAYOI_SOURCE_DIR"); dir != "" {
		return dir
	}
	return defaultCustomRepoDir
}

func customUpdateScript() string {
	p := filepath.Join(customRepoDir(), "scripts", "update-install.sh")
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return p
	}
	return ""
}

func customUpdateLog() string {
	dir := filepath.Join(customRepoDir(), "build")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "custom-update.log")
}

func (m *mayoi) activeDesktop() *desktop {
	for _, f := range m.frames {
		if f.active != nil {
			return f.active
		}
	}
	if len(m.wins) > 0 {
		return m.wins[0]
	}
	return nil
}

func (m *mayoi) tellUpdate(h *desktop, n note) {
	if h == nil {
		h = m.activeDesktop()
	}
	if h == nil {
		return
	}
	h.do(func() { h.a.tell(n) })
}

// startCustomBuild rebases custom onto upstream/main and builds Mayoi.app
// in the background without interrupting the running editor.
func (m *mayoi) startCustomBuild(version string) {
	script := customUpdateScript()
	if script == "" || version == "" || m.updateBuilding || m.updateReadyVer == version || m.updateBuildVer == version {
		return
	}
	m.updateBuildVer = version
	m.updateBuilding = true
	logPath := customUpdateLog()
	go func() {
		defer recoverCrash()
		out, err := exec.Command(script, "--build-only").CombinedOutput()
		_ = os.WriteFile(logPath, out, 0o644)
		mygo.RunOnMain(func() {
			m.updateBuilding = false
			h := m.activeDesktop()
			if err != nil {
				m.tellUpdate(h, note{
					message: "Mayoi " + version + " 自动编译失败（日志见 build/custom-update.log）",
					label:   "重试",
					action:  func() { h.installUpdate() },
				})
				return
			}
			m.updateReadyVer = version
			m.tellUpdate(h, note{
				message: "Mayoi " + version + " 已在后台编译完成",
				label:   "重启安装",
				action:  func() { h.installUpdate() },
			})
		})
	}()
}

func (m *mayoi) launchCustomInstall(h *desktop) {
	script := customUpdateScript()
	if script == "" {
		return
	}
	logPath := customUpdateLog()
	pid := strconv.Itoa(os.Getpid())
	cmd := exec.Command("/bin/sh", "-c", `nohup "$1" --install-only --relaunch --wait-pid "$2" >> "$3" 2>&1 &`, "_", script, pid, logPath)
	if err := cmd.Start(); err != nil {
		m.tellUpdate(h, note{message: "启动安装脚本失败：" + err.Error()})
		return
	}
	m.quitApp(h)
}

func (h *desktop) update() string { return h.m.update }

func (h *desktop) installUpdate() {
	m := h.m
	if customUpdateScript() == "" {
		updater.CheckForUpdates()
		return
	}
	if m.updateBuilding {
		m.tellUpdate(h, note{message: "正在后台编译 Mayoi " + m.updateBuildVer + "，完成后会提示重启安装…"})
		return
	}
	if m.updateReadyVer != "" && (m.update == "" || m.updateReadyVer == m.update) {
		m.launchCustomInstall(h)
		return
	}
	if m.update != "" {
		m.updateBuildVer = ""
		m.startCustomBuild(m.update)
		m.tellUpdate(h, note{message: "开始在后台编译 Mayoi " + m.update + "，完成后会提示重启安装…"})
		return
	}
	if m.updateChecking {
		return
	}
	m.updateChecking = true
	m.tellUpdate(h, note{message: "正在检查上游更新…"})
	go func() {
		defer recoverCrash()
		ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
		defer cancel()
		up, err := mygo.Updater.Check(ctx)
		mygo.RunOnMain(func() {
			m.updateChecking = false
			if err != nil {
				m.tellUpdate(h, note{message: "检查更新失败：" + err.Error()})
				return
			}
			if up == nil || up.Version == "" {
				m.tellUpdate(h, note{message: "当前已是最新版本"})
				return
			}
			m.setUpdate(up.Version)
		})
	}()
}
