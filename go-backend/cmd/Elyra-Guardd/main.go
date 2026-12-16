// Command Elyra-Guardd is the Elyra upgrade guardian.
//
// It lives beside the panel as a resident systemd service and owns the
// riskiest part of a panel self-upgrade: the swap of the binary and the
// frontend, the service restart, and the automatic rollback when the new
// panel fails its health check. The panel keeps the download and checksum
// verification (GitHub proxy, mirror, token logic stay where they are) and
// hands Elyra-Guardd a prepared staging directory over a unix socket.
//
// Protocol (HTTP over unix socket):
//
//	POST /swap  {"version":"5.2.0"}          — run the swap lifecycle once
//	GET  /status                              — current status JSON
package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ─── Config ────────────────────────────────────────────────────────────────

type config struct {
	deployDir     string        // where the panel lives, e.g. /opt/Elyra-Panel
	service       string        // systemd unit name, e.g. Elyra-Panel
	healthURL     string        // must answer 200 when the panel is up
	healthTimeout time.Duration // how long to wait for health after restart
	socket        string        // unix socket path
	stateDir      string        // status.json lives here; /run/Elyra-Guard
	// token 可选鉴权(ELYRA-029):配置 GUARD_TOKEN 后 /swap 与 /status
	// 要求 X-Guard-Token 头;面板读取同一环境变量自动携带。
	token string
}

func loadConfig() config {
	env := func(k, def string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return def
	}
	return config{
		deployDir:     env("PANEL_DEPLOY_DIR", "/opt/Elyra-Panel"),
		service:       env("PANEL_SERVICE", "Elyra-Panel"),
		healthURL:     env("HEALTH_URL", "https://127.0.0.1:443/flow/test"),
		healthTimeout: 60 * time.Second,
		socket:        env("GUARD_SOCKET", "/run/Elyra-Guard/guard.sock"),
		stateDir:      env("GUARD_STATE_DIR", "/run/Elyra-Guard"),
		token:         env("GUARD_TOKEN", ""),
	}
}

// ─── Status ────────────────────────────────────────────────────────────────

type Status struct {
	State     string `json:"state"` // idle | downloading | swapping | done | failed | rolling-back
	Version   string `json:"version"`
	Message   string `json:"message"`
	Percent   int    `json:"percent"`
	UpdatedAt int64  `json:"updatedAt"`
}

// ─── Guard ─────────────────────────────────────────────────────────────────

type Guard struct {
	cfg config

	mu     sync.Mutex
	busy   bool
	status Status
}

func NewGuard(cfg config) *Guard {
	return &Guard{cfg: cfg, status: Status{State: "idle", Message: "就绪", UpdatedAt: time.Now().UnixMilli()}}
}

func (g *Guard) setStatus(state, message string, percent int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.status = Status{State: state, Message: message, Percent: percent, Version: g.status.Version, UpdatedAt: time.Now().UnixMilli()}
	g.persistLocked()
}

func (g *Guard) persistLocked() {
	_ = os.MkdirAll(g.cfg.stateDir, 0o755)
	data, err := json.Marshal(g.status)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(g.cfg.stateDir, "status.json"), data, 0o644)
}

func (g *Guard) current() Status {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status
}

// command runs a shell command, streaming nothing back.
func command(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w (%s)", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (g *Guard) healthy(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	// 本机回环自检:面板证书可能是自签/回源证书,跳过校验仅限此用途。
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // #nosec G402 仅本机健康自检
		},
	}
	for time.Now().Before(deadline) {
		resp, err := client.Get(g.cfg.healthURL)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(time.Second)
	}
	return false
}

// swap performs the prepared swap and the health-check/rollback lifecycle.
// staging must contain bin/Elyra-Panel (and optionally web/) exactly as the panel
// prepared them; the current files are backed up to *.upgrade.old first.
func (g *Guard) swap(staging, version string) error {
	g.mu.Lock()
	if g.busy {
		g.mu.Unlock()
		return errors.New("已有升级任务执行中")
	}
	g.busy = true
	g.status.Version = version
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.busy = false
		g.mu.Unlock()
	}()

	deploy := g.cfg.deployDir
	binDir := filepath.Join(deploy, "bin")
	webDir := filepath.Join(deploy, "web")
	newBin := filepath.Join(staging, "bin", "Elyra-Panel")
	newWeb := filepath.Join(staging, "web")
	newEnv := filepath.Join(staging, "env")

	hasBin := fileExists(newBin)
	hasGuard := fileExists(filepath.Join(staging, "bin", "Elyra-Guardd"))
	hasWeb := isDir(newWeb)
	hasEnv := fileExists(newEnv)
	if !hasBin && !hasGuard && !hasWeb && !hasEnv {
		return errors.New("暂存目录没有可切换的文件")
	}

	g.setStatus("swapping", "停止面板服务", 90)
	if err := command("systemctl", "stop", g.cfg.service); err != nil {
		g.setStatus("failed", "停止服务失败: "+err.Error(), 90)
		return err
	}

	rollback := func(reason string) {
		g.setStatus("rolling-back", reason, 92)
		_ = command("systemctl", "stop", g.cfg.service)
		if hasBin {
			if fileExists(filepath.Join(binDir, "Elyra-Panel.upgrade.old")) {
				_ = os.Rename(filepath.Join(binDir, "Elyra-Panel"), filepath.Join(binDir, "Elyra-Panel.failed"))
				_ = os.Rename(filepath.Join(binDir, "Elyra-Panel.upgrade.old"), filepath.Join(binDir, "Elyra-Panel"))
			}
		}
		if hasGuard {
			guardPath := filepath.Join(binDir, "Elyra-Guardd")
			if fileExists(guardPath + ".upgrade.old") {
				_ = os.Rename(guardPath, guardPath+".failed")
				_ = os.Rename(guardPath+".upgrade.old", guardPath)
			}
		}
		if hasWeb {
			if isDir(webDir + ".upgrade.old") {
				_ = os.RemoveAll(webDir + ".failed")
				_ = os.Rename(webDir, webDir+".failed")
				_ = os.Rename(webDir+".upgrade.old", webDir)
			}
		}
		if hasEnv {
			envPath := filepath.Join(deploy, ".env")
			if fileExists(envPath + ".upgrade.old") {
				_ = os.Rename(envPath, envPath+".failed")
				_ = os.Rename(envPath+".upgrade.old", envPath)
			}
		}
		_ = command("systemctl", "start", g.cfg.service)
		g.setStatus("failed", reason+"(已回滚到旧版本)", 96)
	}

	if hasBin {
		_ = os.Remove(filepath.Join(binDir, "Elyra-Panel.upgrade.old"))
		if err := os.Rename(filepath.Join(binDir, "Elyra-Panel"), filepath.Join(binDir, "Elyra-Panel.upgrade.old")); err != nil {
			rollback("备份旧二进制失败: " + err.Error())
			return err
		}
		if err := os.Rename(newBin, filepath.Join(binDir, "Elyra-Panel")); err != nil {
			rollback("安装新二进制失败: " + err.Error())
			return err
		}
		if err := os.Chmod(filepath.Join(binDir, "Elyra-Panel"), 0o755); err != nil {
			rollback("设置权限失败: " + err.Error())
			return err
		}
	}
	if hasWeb {
		_ = os.RemoveAll(webDir + ".upgrade.old")
		if err := os.Rename(webDir, webDir+".upgrade.old"); err != nil {
			rollback("备份旧前端失败: " + err.Error())
			return err
		}
		if err := os.Rename(newWeb, webDir); err != nil {
			rollback("安装新前端失败: " + err.Error())
			return err
		}
	}
	if hasEnv {
		envPath := filepath.Join(deploy, ".env")
		_ = os.Remove(envPath + ".upgrade.old")
		if err := os.Rename(envPath, envPath+".upgrade.old"); err != nil {
			rollback("备份 .env 失败: " + err.Error())
			return err
		}
		if err := os.Rename(newEnv, envPath); err != nil {
			rollback("安装新 .env 失败: " + err.Error())
			return err
		}
	}

	g.setStatus("swapping", "启动面板服务并等待健康检查", 94)
	if err := command("systemctl", "start", g.cfg.service); err != nil {
		rollback("启动服务失败: " + err.Error())
		return err
	}

	if !g.healthy(g.cfg.healthTimeout) {
		rollback("健康检查失败")
		return errors.New("健康检查失败,已回滚")
	}

	// 成功:清理备份
	_ = os.Remove(filepath.Join(binDir, "Elyra-Panel.upgrade.old"))
	_ = os.Remove(filepath.Join(binDir, "Elyra-Guardd.upgrade.old"))
	_ = os.RemoveAll(webDir + ".upgrade.old")
	_ = os.Remove(filepath.Join(deploy, ".env.upgrade.old"))
	g.setStatus("done", "升级完成", 100)
	return nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ─── HTTP over unix socket ─────────────────────────────────────────────────

func (g *Guard) handler() http.Handler {
	mux := http.NewServeMux()
	authorized := func(r *http.Request) bool {
		// 修复(ELYRA-029):GUARD_TOKEN 未配置时维持历史行为(本地部署默认);
		// 配置后要求 X-Guard-Token,阻断同机其他进程触发二进制替换。
		return g.cfg.token == "" || r.Header.Get("X-Guard-Token") == g.cfg.token
	}
	mux.HandleFunc("/swap", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !authorized(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var req struct {
			Version string `json:"version"`
			Staging string `json:"staging"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if req.Staging == "" {
			req.Staging = filepath.Join(g.cfg.deployDir, "staging")
		}
		go func() {
			if err := g.swap(req.Staging, req.Version); err != nil {
				log.Printf("swap failed: %v", err)
			}
		}()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"accepted": "true"})
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(g.current())
	})
	return mux
}

func main() {
	cfg := loadConfig()
	g := NewGuard(cfg)

	_ = os.MkdirAll(filepath.Dir(cfg.socket), 0o755)
	_ = os.Remove(cfg.socket)
	listener, err := net.Listen("unix", cfg.socket)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	_ = os.Chmod(cfg.socket, 0o660)

	log.Printf("Elyra-Guardd 就绪: deploy=%s service=%s socket=%s", cfg.deployDir, cfg.service, cfg.socket)
	server := &http.Server{Handler: g.handler()}
	log.Fatal(server.Serve(listener))
}
