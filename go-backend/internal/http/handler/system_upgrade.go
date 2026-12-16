package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	osexec "os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"go-backend/internal/config"
	"go-backend/internal/http/response"
)

const (
	panelDeployDirEnv          = "PANEL_DEPLOY_DIR"
	panelServiceUnitEnv        = "ELYRA_PANEL_SERVICE"
	defaultPanelDeployDir      = "/opt/Elyra-Panel"
	defaultPanelServiceUnit    = "Elyra-Panel"
	maxSystemUpgradeAssetBytes = 256 << 20 // binaries and frontend tarballs
	systemUpgradeMessage       = "升级 helper 已启动，面板服务将短暂重启"
	systemUpgradeConflictError = "已有面板升级任务执行中"
)

var safeServiceUnitPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]*$`)
var systemUpgradeReleaseBaseURL = githubHTMLBase
var systemUpgradeAPIBaseURL = githubAPIBase
var systemUpgradeHTTPGet = func(client *http.Client, url string) (*http.Response, error) {
	return client.Get(url)
}

// systemUpgradeCommandOK runs a capability probe command; tests replace it.
var systemUpgradeCommandOK = func(ctx context.Context, name string, args ...string) error {
	return osexec.CommandContext(ctx, name, args...).Run()
}

// systemUpgradeIsRoot reports whether the panel runs as root, which the
// systemd-based self-upgrade needs to manage services; tests replace it.
var systemUpgradeIsRoot = func() bool { return os.Geteuid() == 0 }

// systemUpgradeStartHelper starts the detached upgrade helper; tests replace it.
// A plain transient service (no timer) runs the helper immediately: systemd
// timers default to AccuracySec=1min, which delays the file swap by up to a
// minute. The helper script sleeps 2s first, giving the HTTP response time
// to flush before the panel stops.
var systemUpgradeStartHelper = func(ctx context.Context, helperUnit, scriptPath string) (string, error) {
	out, err := osexec.CommandContext(ctx, "systemd-run",
		"--unit="+helperUnit,
		"--description=Elyra panel upgrade",
		scriptPath).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("启动升级 helper 失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return helperUnit, nil
}

type systemUpgradeExecutor struct {
	deployDir   string
	serviceUnit string
}

type systemUpgradeCapabilityData struct {
	Capable     bool     `json:"capable"`
	Reasons     []string `json:"reasons"`
	DeployDir   string   `json:"deployDir"`
	ServiceUnit string   `json:"serviceUnit"`
}

type systemUpgradeReleaseData struct {
	Version     string `json:"version"`
	Name        string `json:"name"`
	PublishedAt string `json:"publishedAt"`
	Prerelease  bool   `json:"prerelease"`
	Channel     string `json:"channel"`
}

type systemUpgradeVersionData struct {
	CurrentVersion string                      `json:"currentVersion"`
	LatestVersion  string                      `json:"latestVersion"`
	HasUpdate      bool                        `json:"hasUpdate"`
	Channel        string                      `json:"channel"`
	Reason         string                      `json:"reason,omitempty"`
	Capability     systemUpgradeCapabilityData `json:"capability"`
}

type systemUpgradeCheckData struct {
	CurrentVersion string                      `json:"currentVersion"`
	LatestVersion  string                      `json:"latestVersion"`
	HasUpdate      bool                        `json:"hasUpdate"`
	Channel        string                      `json:"channel"`
	Capability     systemUpgradeCapabilityData `json:"capability"`
	Releases       []systemUpgradeReleaseData  `json:"releases"`
}

type systemUpgradeRunData struct {
	Version       string `json:"version"`
	Channel       string `json:"channel"`
	BackendAsset  string `json:"backendAsset"`
	FrontendAsset string `json:"frontendAsset"`
	HelperUnit    string `json:"helperUnit"`
	Message       string `json:"message"`
}

type systemUpgradeRequest struct {
	Version string `json:"version"`
	Channel string `json:"channel"`
}

func newSystemUpgradeExecutor() *systemUpgradeExecutor {
	deployDir := strings.TrimSpace(os.Getenv(panelDeployDirEnv))
	if deployDir == "" {
		deployDir = defaultPanelDeployDir
	}
	serviceUnit := strings.TrimSpace(config.IdentityEnv(panelServiceUnitEnv))
	if serviceUnit == "" {
		serviceUnit = defaultPanelServiceUnit
	}
	return &systemUpgradeExecutor{deployDir: deployDir, serviceUnit: serviceUnit}
}

func currentPanelVersion() string {
	version := ""
	for _, key := range []string{"ELYRA_VERSION"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			version = v
			break
		}
	}
	if version == "" {
		return "dev"
	}
	return version
}

func validateServiceUnitName(value string) error {
	if value == "" {
		return fmt.Errorf("systemd 服务名不能为空")
	}
	if !safeServiceUnitPattern.MatchString(value) {
		return fmt.Errorf("systemd 服务名不安全: %s", value)
	}
	return nil
}

func validateUpgradeVersion(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("upgrade version is empty")
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("unsafe upgrade version: contains control character")
		}
	}
	return nil
}

// deployDirPathPattern guards values embedded into the helper script.
var deployDirPathPattern = regexp.MustCompile(`^/[A-Za-z0-9._/@+-]*$`)

func validateDeployDir(value string) error {
	if !filepath.IsAbs(value) {
		return fmt.Errorf("部署目录必须是绝对路径")
	}
	if !deployDirPathPattern.MatchString(value) {
		return fmt.Errorf("部署目录包含不支持的字符: %s", value)
	}
	return nil
}

func (e *systemUpgradeExecutor) binDir() string     { return filepath.Join(e.deployDir, "bin") }
func (e *systemUpgradeExecutor) binaryPath() string { return filepath.Join(e.binDir(), "Elyra-Panel") }
func (e *systemUpgradeExecutor) newBinaryPath() string {
	return e.binaryPath() + ".new"
}
func (e *systemUpgradeExecutor) webDir() string { return filepath.Join(e.deployDir, "web") }
func (e *systemUpgradeExecutor) newWebDir() string {
	return e.webDir() + ".new"
}
func (e *systemUpgradeExecutor) envPath() string { return filepath.Join(e.deployDir, ".env") }
func (e *systemUpgradeExecutor) upgradeScriptPath() string {
	return filepath.Join(e.deployDir, "upgrade.sh")
}

// backendAssetName is the release asset holding the panel binary for the
// architecture this binary runs on.
func (e *systemUpgradeExecutor) backendAssetName() string {
	switch runtime.GOARCH {
	case "arm64":
		return "Elyra-Panel-linux-arm64"
	default:
		return "Elyra-Panel-linux-amd64"
	}
}

const frontendAssetName = "Elyra-Panel-frontend.tar.gz"

// guarddAssetName returns the guardian's release asset for this arch.
func guarddAssetName() string {
	switch runtime.GOARCH {
	case "arm64":
		return "Elyra-Guardd-linux-arm64"
	default:
		return "Elyra-Guardd-linux-amd64"
	}
}

// guarddSocketPath is the upgrade guardian's unix socket; when it answers,
// the swap/restart/rollback lifecycle is delegated to guardd.
const guarddSocketPath = "/run/Elyra-Guard/guard.sock"

// healthURL derives the backend health endpoint the helper probes from the
// BACKEND_PORT entry of .env (a bare port, or a host:port listen address).
func (e *systemUpgradeExecutor) healthURL() string {
	port := strings.Trim(strings.TrimSpace(readEnvValue(e.envPath(), "BACKEND_PORT")), `"'`)
	if port == "" {
		port = "443"
	}
	if strings.Contains(port, ":") {
		return "https://" + port + "/flow/test"
	}
	return "https://127.0.0.1:" + port + "/flow/test"
}

// readEnvValue reads KEY=VALUE from an env file, keeping the last match.
func readEnvValue(path, key string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	value := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == key {
			value = strings.TrimSpace(v)
		}
	}
	return value
}

func (e *systemUpgradeExecutor) capability(ctx context.Context) systemUpgradeCapabilityData {
	reasons := make([]string, 0)
	if err := validateDeployDir(e.deployDir); err != nil {
		reasons = append(reasons, err.Error())
	}
	if err := validateServiceUnitName(e.serviceUnit); err != nil {
		reasons = append(reasons, err.Error())
	}
	if info, err := os.Stat(e.deployDir); err != nil {
		reasons = append(reasons, "部署目录不可用: "+err.Error())
	} else if !info.IsDir() {
		reasons = append(reasons, "部署目录不是文件夹")
	}
	if info, err := os.Stat(e.binaryPath()); err != nil {
		reasons = append(reasons, "面板二进制不可用: "+err.Error()+"（是否用 panel_install.sh 部署？）")
	} else if info.IsDir() {
		reasons = append(reasons, "面板二进制路径不是文件")
	}
	if info, err := os.Stat(e.envPath()); err != nil {
		reasons = append(reasons, "部署.env不可用: "+err.Error())
	} else if info.IsDir() {
		reasons = append(reasons, "部署.env不是文件")
	}
	if info, err := os.Stat(e.webDir()); err != nil {
		reasons = append(reasons, "前端目录不可用: "+err.Error())
	} else if !info.IsDir() {
		reasons = append(reasons, "前端目录不是文件夹")
	}
	if !systemUpgradeIsRoot() {
		reasons = append(reasons, "面板未以 root 运行，无法管理系统服务")
	}
	if err := systemUpgradeCommandOK(ctx, "systemctl", "--version"); err != nil {
		reasons = append(reasons, fmt.Sprintf("systemctl 不可用: %v", err))
	}
	if err := systemUpgradeCommandOK(ctx, "systemd-run", "--version"); err != nil {
		reasons = append(reasons, fmt.Sprintf("systemd-run 不可用: %v", err))
	}
	if validateServiceUnitName(e.serviceUnit) == nil {
		if err := systemUpgradeCommandOK(ctx, "systemctl", "cat", e.serviceUnit); err != nil {
			reasons = append(reasons, fmt.Sprintf("systemd 服务 %s 不存在: %v", e.serviceUnit, err))
		}
	}

	return systemUpgradeCapabilityData{
		Capable:     len(reasons) == 0,
		Reasons:     reasons,
		DeployDir:   e.deployDir,
		ServiceUnit: e.serviceUnit,
	}
}

func (e *systemUpgradeExecutor) helperScript() (string, error) {
	if err := validateDeployDir(e.deployDir); err != nil {
		return "", err
	}
	if err := validateServiceUnitName(e.serviceUnit); err != nil {
		return "", err
	}
	script := `#!/usr/bin/env bash
set -eu

DEPLOY_DIR="__DEPLOY_DIR__"
SERVICE="__SERVICE__"
HEALTH_URL="__HEALTH_URL__"
LOG="$DEPLOY_DIR/upgrade.log"

log() { echo "[$(date '+%Y-%m-%d %H:%M:%S')] $*" | tee -a "$LOG"; }

STATUS_FILE="$DEPLOY_DIR/data/upgrade-status.json"
status() {
  mkdir -p "$(dirname "$STATUS_FILE")"
  printf '{"phase":"%s","message":"%s","percent":%s,"updatedAt":%s}\n' \
    "$1" "$(echo "$2" | sed 's/\\/\\\\/g; s/"/\\"/g')" "$3" "$(date +%s%3N)" > "$STATUS_FILE"
}

BIN_DIR="$DEPLOY_DIR/bin"
WEB_DIR="$DEPLOY_DIR/web"
NEW_BIN="$BIN_DIR/Elyra-Panel.new"
NEW_WEB="$WEB_DIR.new"

echo "" > "$LOG"
log "开始面板升级 (systemd)"
log "部署目录: $DEPLOY_DIR"

# 等待面板响应完本次升级请求
sleep 2

status swapping "切换面板文件" 96
log "停止面板服务..."
if ! systemctl stop "$SERVICE"; then
  log "错误: 停止服务失败"
  status failed "停止服务失败" 96
  exit 1
fi

if [ -f "$NEW_BIN" ]; then
  rm -f "$BIN_DIR/Elyra-Panel.upgrade.old"
  mv "$BIN_DIR/Elyra-Panel" "$BIN_DIR/Elyra-Panel.upgrade.old"
  mv "$NEW_BIN" "$BIN_DIR/Elyra-Panel"
  chmod 0755 "$BIN_DIR/Elyra-Panel"
fi
if [ -d "$NEW_WEB" ]; then
  rm -rf "$WEB_DIR.upgrade.old"
  mv "$WEB_DIR" "$WEB_DIR.upgrade.old"
  mv "$NEW_WEB" "$WEB_DIR"
  chown -R root:root "$WEB_DIR" 2>/dev/null || true
fi

log "启动面板服务..."
if ! systemctl start "$SERVICE"; then
  log "错误: 启动服务失败"
  status failed "启动服务失败" 96
  exit 1
fi

healthy=false
for _ in $(seq 1 60); do
  if curl -kfsS "$HEALTH_URL" >/dev/null 2>&1 || wget -q --no-check-certificate -O /dev/null "$HEALTH_URL" 2>/dev/null; then
    healthy=true
    break
  fi
  sleep 1
done

if [ "$healthy" = "true" ]; then
  log "面板已恢复，清理旧版本..."
  rm -f "$BIN_DIR/Elyra-Panel.upgrade.old" "$BIN_DIR/paneld.upgrade.bak"
  rm -rf "$WEB_DIR.upgrade.old" "$WEB_DIR.upgrade.bak"
  rm -f "$DEPLOY_DIR/.env.upgrade.bak"
  log "升级完成"
  status done "升级完成" 100
  exit 0
fi

log "错误: 面板启动后健康检查失败，回滚到旧版本..."
systemctl stop "$SERVICE" 2>/dev/null || true
if [ -f "$DEPLOY_DIR/.env.upgrade.bak" ]; then
  # 恢复升级前的 .env，避免面板显示新版本号而实际运行旧二进制
  mv "$DEPLOY_DIR/.env.upgrade.bak" "$DEPLOY_DIR/.env"
fi
if [ -f "$BIN_DIR/paneld.upgrade.old" ]; then
  mv "$BIN_DIR/paneld" "$BIN_DIR/paneld.failed"
  mv "$BIN_DIR/paneld.upgrade.old" "$BIN_DIR/paneld"
fi
if [ -d "$WEB_DIR.upgrade.old" ]; then
  rm -rf "$WEB_DIR.failed"
  mv "$WEB_DIR" "$WEB_DIR.failed"
  mv "$WEB_DIR.upgrade.old" "$WEB_DIR"
fi
systemctl start "$SERVICE" 2>/dev/null || true
log "回滚完成，请检查面板日志"
status failed "健康检查失败，已回滚到旧版本" 96
exit 1
`
	script = strings.ReplaceAll(script, "__DEPLOY_DIR__", e.deployDir)
	script = strings.ReplaceAll(script, "__SERVICE__", e.serviceUnit)
	script = strings.ReplaceAll(script, "__HEALTH_URL__", e.healthURL())
	return script, nil
}

func (e *systemUpgradeExecutor) updateEnvVersion(envPath, version string) error {
	if err := validateUpgradeVersion(version); err != nil {
		return err
	}
	mode, err := fileModeOrDefault(envPath, 0o600)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(envPath)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	for _, key := range []string{"ELYRA_VERSION"} {
		found := false
		for i, line := range lines {
			if strings.HasPrefix(line, key+"=") {
				lines[i] = key + "=" + version
				found = true
			}
		}
		if !found {
			lines = append(lines, key+"="+version)
		}
	}
	return writeFileWithMode(envPath, []byte(strings.Join(lines, "\n")+"\n"), mode)
}

func (e *systemUpgradeExecutor) backupFile(path string) (string, error) {
	mode, err := fileModeOrDefault(path, 0o600)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	backupPath := path + ".upgrade.bak"
	if err := writeFileWithMode(backupPath, data, mode); err != nil {
		return "", err
	}
	return backupPath, nil
}

func (e *systemUpgradeExecutor) restoreBackup(path string) error {
	backupPath := path + ".upgrade.bak"
	mode, err := fileModeOrDefault(backupPath, 0o600)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(backupPath)
	if err != nil {
		return err
	}
	return writeFileWithMode(path, data, mode)
}

func (e *systemUpgradeExecutor) restoreUpgradeBackups(paths ...string) error {
	var errs []string
	for _, path := range paths {
		if err := e.restoreBackup(path); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", path, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (e *systemUpgradeExecutor) cleanupNewFiles() {
	_ = os.Remove(e.newBinaryPath())
	_ = os.RemoveAll(e.newWebDir())
}

func (h *Handler) buildSystemUpgradeDownloadURL(version, filename string) string {
	enabled, proxyURL := h.getGithubProxyConfig()
	base := fmt.Sprintf("%s/%s/releases/download/%s/%s", strings.TrimRight(systemUpgradeReleaseBaseURL, "/"), githubRepo, version, filename)
	if enabled && !isPanelGithubMirror(proxyURL) {
		return fmt.Sprintf("%s/%s", proxyURL, base)
	}
	return base
}

// fetchSystemUpgradeReleases lists releases through the panel's GitHub
// proxy when one is set, sharing the cache of node upgrades. A shared proxy
// often has its API quota used up, so a failure retries directly with the
// panel's own quota (and GITHUB_TOKEN).
func (h *Handler) fetchSystemUpgradeReleases() ([]githubRelease, error) {
	enabled, proxyURL := h.getGithubProxyConfig()
	if !enabled || isPanelGithubMirror(proxyURL) || githubToken() != "" {
		return fetchGitHubReleases()
	}
	return cachedGitHubReleases(githubRepo, func() ([]githubRelease, error) {
		client := &http.Client{Timeout: 15 * time.Second}
		url := fmt.Sprintf("%s/%s/repos/%s/releases?per_page=50", proxyURL, strings.TrimRight(systemUpgradeAPIBaseURL, "/"), githubRepo)
		resp, err := systemUpgradeHTTPGet(client, url)
		if err == nil {
			releases, decodeErr := decodeGitHubReleases(resp)
			resp.Body.Close()
			if decodeErr == nil {
				return releases, nil
			}
			err = decodeErr
		}
		releases, directErr := requestGitHubReleases()
		if directErr != nil {
			return nil, fmt.Errorf("通过加速代理：%v；直连：%w", err, directErr)
		}
		return releases, nil
	})
}

func (h *Handler) resolveSystemUpgradeLatestReleaseByChannel(channel string) (string, error) {
	normalizedChannel := normalizeReleaseChannel(channel)
	releases, err := h.fetchSystemUpgradeReleases()
	if err != nil {
		// The github.com redirect is not rate limited like the API.
		if normalizedChannel == releaseChannelStable {
			if tag, redirectErr := latestStableFromRedirect(); redirectErr == nil {
				return tag, nil
			}
		}
		return "", err
	}

	if tag, ok := latestReleaseTag(releases, normalizedChannel); ok {
		return tag, nil
	}

	return "", fmt.Errorf("未找到%s版本号", releaseChannelLabel(normalizedChannel))
}

func fileModeOrDefault(path string, fallback os.FileMode) (os.FileMode, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fallback, nil
		}
		return 0, err
	}
	return info.Mode().Perm(), nil
}

func writeFileWithMode(path string, data []byte, mode os.FileMode) error {
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func (h *Handler) downloadReleaseAsset(version, filename string) ([]byte, error) {
	if githubToken() != "" {
		// Private repository: fetch with the token, as the mirror does.
		path, err := ghMirrorFetch(&ghMirrorUpstream{url: fmt.Sprintf("%s/%s/releases/download/%s/%s", ghMirrorBases.github, githubRepo, version, filename)})
		if err != nil {
			return nil, fmt.Errorf("下载%s失败: %v", filename, err)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读取%s失败: %v", filename, err)
		}
		if len(body) > maxSystemUpgradeAssetBytes || len(bytes.TrimSpace(body)) == 0 {
			return nil, fmt.Errorf("下载%s内容无效", filename)
		}
		return body, nil
	}
	url := h.buildSystemUpgradeDownloadURL(version, filename)
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := systemUpgradeHTTPGet(client, url)
	if err != nil {
		return nil, fmt.Errorf("下载%s失败: %v", filename, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("下载%s返回 %d: %s", filename, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	total := resp.ContentLength
	body := &bytes.Buffer{}
	_, err = io.Copy(body, io.LimitReader(
		io.TeeReader(resp.Body, systemUpgradeProgress.countingWriter(total)),
		maxSystemUpgradeAssetBytes+1,
	))
	if err != nil {
		return nil, fmt.Errorf("读取%s失败: %v", filename, err)
	}
	if body.Len() > maxSystemUpgradeAssetBytes {
		return nil, fmt.Errorf("下载%s过大", filename)
	}
	if len(bytes.TrimSpace(body.Bytes())) == 0 {
		return nil, fmt.Errorf("下载%s内容为空", filename)
	}
	return body.Bytes(), nil
}

// verifyReleaseChecksum checks that data matches the hex digest published in
// the "<asset>.sha256" file (the format sha256sum writes), then verifies
// the Ed25519 release signature over the checksum file itself.
func (h *Handler) verifyReleaseChecksum(version, filename string, data []byte) error {
	sum, err := h.downloadReleaseAsset(version, filename+".sha256")
	if err != nil {
		return err
	}
	fields := strings.Fields(string(sum))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return fmt.Errorf("%s.sha256 格式无效", filename)
	}
	digest := sha256.Sum256(data)
	if !strings.EqualFold(fields[0], hex.EncodeToString(digest[:])) {
		return fmt.Errorf("%s 校验和不匹配", filename)
	}
	if err := h.verifyReleaseChecksumSignature(version, filename, sum); err != nil {
		return err
	}
	return nil
}

// downloadAndVerifyAsset downloads an asset and its published checksum, and
// verifies the two match.
// guarddClient returns an HTTP client speaking over the guardian's unix socket.
func guarddClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", guarddSocketPath)
			},
		},
	}
}

// guarddAuthHeader attaches the optional guardian token (ELYRA-029): the
// panel reads the same GUARD_TOKEN env as guardd, so opt-in authentication
// works without any deployment change beyond setting the variable.
func guarddAuthHeader(req *http.Request) {
	if tok := strings.TrimSpace(os.Getenv("GUARD_TOKEN")); tok != "" {
		req.Header.Set("X-Guard-Token", tok)
	}
}

// guarddAlive reports whether the guardian answers on its socket.
func guarddAlive() bool {
	req, err := http.NewRequest(http.MethodGet, "http://guardd/status", nil)
	if err != nil {
		return false
	}
	guarddAuthHeader(req)
	resp, err := guarddClient().Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// guarddSubmitSwap hands the prepared staging directory to the guardian.
func guarddSubmitSwap(staging, version string) error {
	body, _ := json.Marshal(map[string]string{"version": version, "staging": staging})
	req, err := http.NewRequest(http.MethodPost, "http://guardd/swap", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	guarddAuthHeader(req)
	resp, err := guarddClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("guardd /swap: %d", resp.StatusCode)
	}
	return nil
}

// prepareGuarddStaging assembles <deployDir>/staging/{bin/paneld,web,env}
// from the files the panel already wrote and verified. The .env keeps its
// current version values and only bumps the version key in the staged copy.
func prepareGuarddStaging(exec *systemUpgradeExecutor, version string, guarddData []byte) error {
	staging := filepath.Join(exec.deployDir, "staging")
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(staging, "bin"), 0o755); err != nil {
		return err
	}
	if err := os.Rename(exec.newBinaryPath(), filepath.Join(staging, "bin", "Elyra-Panel")); err != nil {
		return err
	}
	if len(guarddData) > 0 {
		if err := os.WriteFile(filepath.Join(staging, "bin", "Elyra-Guardd"), guarddData, 0o755); err != nil {
			return err
		}
	}
	if err := os.Rename(exec.newWebDir(), filepath.Join(staging, "web")); err != nil {
		return err
	}
	envData, err := os.ReadFile(exec.envPath())
	if err != nil {
		return err
	}
	updated := setEnvVersionValue(string(envData), "ELYRA_VERSION", version)
	if err := os.WriteFile(filepath.Join(staging, "env"), []byte(updated), 0o600); err != nil {
		return err
	}
	return nil
}

// setEnvVersionValue upserts key=version into a .env-style document.
func setEnvVersionValue(envText, key, version string) string {
	trimmed := strings.TrimSuffix(envText, "\n")
	var lines []string
	if trimmed != "" {
		lines = strings.Split(trimmed, "\n")
	}
	found := false
	for i, line := range lines {
		if strings.HasPrefix(line, key+"=") {
			lines[i] = key + "=" + version
			found = true
		}
	}
	if !found {
		lines = append(lines, key+"="+version)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (h *Handler) downloadAndVerifyAsset(version, filename string) ([]byte, error) {
	data, err := h.downloadReleaseAsset(version, filename)
	if err != nil {
		return nil, err
	}
	if err := h.verifyReleaseChecksum(version, filename, data); err != nil {
		return nil, err
	}
	return data, nil
}

func releasesForChannel(releases []githubRelease, channel string) []systemUpgradeReleaseData {
	channel = normalizeReleaseChannel(channel)
	items := make([]systemUpgradeReleaseData, 0, len(releases))
	for _, r := range releases {
		if r.Draft {
			continue
		}
		tag := strings.TrimSpace(r.TagName)
		if tag == "" {
			continue
		}
		itemChannel := releaseChannelFromTag(tag)
		if itemChannel != channel {
			continue
		}
		items = append(items, systemUpgradeReleaseData{
			Version:     tag,
			Name:        r.Name,
			PublishedAt: r.PublishedAt,
			Prerelease:  itemChannel == releaseChannelDev,
			Channel:     itemChannel,
		})
	}
	sortReleasesNewestFirst(items)
	return items
}

func decodeSystemUpgradeRequest(r *http.Request, req *systemUpgradeRequest) error {
	defer r.Body.Close()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(req)
}

func systemUpgradeVersionResponse(current, channel, latest string, lookupErr error, capability systemUpgradeCapabilityData) systemUpgradeVersionData {
	data := systemUpgradeVersionData{
		CurrentVersion: current,
		LatestVersion:  latest,
		HasUpdate:      releaseIsNewer(current, latest),
		Channel:        channel,
		Capability:     capability,
	}
	if lookupErr != nil {
		data.LatestVersion = ""
		data.HasUpdate = false
		data.Reason = lookupErr.Error()
	}
	return data
}

func (h *Handler) systemVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	channel := releaseChannelStable
	current := currentPanelVersion()
	exec := newSystemUpgradeExecutor()
	capability := exec.capability(r.Context())
	latest, err := resolveLatestReleaseFreshFirst(channel, h)
	data := systemUpgradeVersionResponse(current, channel, latest, err, capability)
	response.WriteJSON(w, response.OK(data))
}

// resolveLatestReleaseFreshFirst resolves the latest release with the
// github.com /releases/latest redirect as the preferred source: it is not
// subject to the API rate limit and never serves a stale cached list,
// unlike API proxies. The releases list stays the fallback.
func resolveLatestReleaseFreshFirst(channel string, h *Handler) (string, error) {
	normalizedChannel := normalizeReleaseChannel(channel)
	if normalizedChannel == releaseChannelStable {
		if tag, err := latestStableFromRedirect(); err == nil {
			return tag, nil
		}
	}
	return h.resolveSystemUpgradeLatestReleaseByChannel(normalizedChannel)
}

func (h *Handler) systemCheckUpdates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req systemUpgradeRequest
	if err := decodeSystemUpgradeRequest(r, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	channel := normalizeReleaseChannel(req.Channel)
	current := currentPanelVersion()
	exec := newSystemUpgradeExecutor()
	capability := exec.capability(r.Context())

	githubReleases, listErr := h.fetchSystemUpgradeReleases()
	releases := releasesForChannel(githubReleases, channel)
	latest := ""
	if len(releases) > 0 {
		latest = releases[0].Version
	}
	// The github.com /releases/latest redirect is authoritative and immune
	// to API rate limits and stale proxy caches: prefer it for the stable
	// channel, and use it as a fallback when the list cannot be fetched.
	if channel == releaseChannelStable {
		if tag, redirectErr := latestStableFromRedirect(); redirectErr == nil &&
			releaseIsNewer(latest, tag) {
			latest = tag
		}
	}
	if listErr != nil && latest == "" {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("获取版本列表失败: %v", listErr)))
		return
	}
	response.WriteJSON(w, response.OK(systemUpgradeCheckData{
		CurrentVersion: current,
		LatestVersion:  latest,
		HasUpdate:      releaseIsNewer(current, latest),
		Channel:        channel,
		Capability:     capability,
		Releases:       releases,
	}))
}

func (h *Handler) systemUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	if !h.systemUpgradeMu.TryLock() {
		response.WriteJSON(w, response.ErrDefault(systemUpgradeConflictError))
		return
	}
	defer h.systemUpgradeMu.Unlock()

	var req systemUpgradeRequest
	if err := decodeSystemUpgradeRequest(r, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	data, err := h.performSystemUpgrade(r.Context(), normalizeReleaseChannel(req.Channel), strings.TrimSpace(req.Version))
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(data))
}

// StartAutoUpgradeLoop runs the automatic upgrade window (MMWX-style):
// when enabled, a ticker checks every 2 minutes whether the local time is
// inside the configured window and a newer stable release exists, then
// upgrades through the same lifecycle as the manual flow.
func (h *Handler) StartAutoUpgradeLoop() {
	go func() {
		ticker := time.NewTicker(2 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			h.autoUpgradeTick()
		}
	}()
}

func (h *Handler) autoUpgradeTick() {
	cfg, err := h.repo.GetConfigByName("auto_upgrade_enabled")
	if err != nil || cfg == nil || strings.TrimSpace(cfg.Value) != "true" {
		return
	}
	winCfg, _ := h.repo.GetConfigByName("auto_upgrade_window")
	window := "03:00-06:00"
	if winCfg != nil && strings.TrimSpace(winCfg.Value) != "" {
		window = strings.TrimSpace(winCfg.Value)
	}
	if !autoUpgradeInWindow(window, time.Now()) {
		return
	}
	if !h.systemUpgradeMu.TryLock() {
		return
	}
	defer h.systemUpgradeMu.Unlock()

	latest, err := h.resolveSystemUpgradeLatestReleaseByChannel(releaseChannelStable)
	if err != nil {
		log.Printf("自动升级:获取最新版本失败: %v", err)
		return
	}
	if !releaseIsNewer(currentPanelVersion(), latest) {
		return
	}
	log.Printf("自动升级:时段 %s 内发现新版本 %s,开始升级", window, latest)
	if _, err := h.performSystemUpgrade(context.Background(), releaseChannelStable, latest); err != nil {
		log.Printf("自动升级失败: %v", err)
	}
}

// autoUpgradeInWindow reports whether now falls inside a HH:MM-HH:MM window
// (the panel's local time, same-day window).
func autoUpgradeInWindow(window string, now time.Time) bool {
	parts := strings.SplitN(window, "-", 2)
	if len(parts) != 2 {
		return false
	}
	parse := func(s string) (int, int, bool) {
		hp := strings.SplitN(strings.TrimSpace(s), ":", 2)
		if len(hp) != 2 {
			return 0, 0, false
		}
		var h, m int
		if _, err := fmt.Sscanf(hp[0]+":"+hp[1], "%d:%d", &h, &m); err != nil {
			return 0, 0, false
		}
		return h, m, true
	}
	sh, sm, ok1 := parse(parts[0])
	eh, em, ok2 := parse(parts[1])
	if !ok1 || !ok2 {
		return false
	}
	mins := now.Hour()*60 + now.Minute()
	start := sh*60 + sm
	end := eh*60 + em
	if end <= start {
		end += 24 * 60 // 跨零点窗口
	}
	if mins >= start && mins < end {
		return true
	}
	if end > 24*60 && mins < end-24*60 {
		return true
	}
	return false
}

// performSystemUpgrade runs the full self-upgrade lifecycle. It is shared by
// the manual endpoint and the automatic upgrade window.
func (h *Handler) performSystemUpgrade(ctx context.Context, channel, requestedVersion string) (systemUpgradeRunData, error) {
	exec := newSystemUpgradeExecutor()
	capability := exec.capability(ctx)
	if !capability.Capable {
		return systemUpgradeRunData{}, fmt.Errorf("当前环境不支持面板自升级: %s", strings.Join(capability.Reasons, "; "))
	}
	version := strings.TrimSpace(requestedVersion)
	if version == "" {
		var err error
		version, err = h.resolveSystemUpgradeLatestReleaseByChannel(channel)
		if err != nil {
			return systemUpgradeRunData{}, fmt.Errorf("获取最新%s失败: %v", releaseChannelLabel(channel), err)
		}
	}

	// 进度跟踪:下载/校验/写入阶段面板仍在线,前端可实时轮询。
	systemUpgradeProgress.begin(version, filepath.Join(exec.deployDir, "data", "upgrade-status.json"))

	// Download everything first: a broken release fails fast, before any
	// file on the panel server is touched.
	backendAsset := exec.backendAssetName()
	systemUpgradeProgress.beginAsset(backendAsset, 0, 2)
	backendData, err := h.downloadAndVerifyAsset(version, backendAsset)
	if err != nil {
		systemUpgradeProgress.fail("下载或校验 " + backendAsset + " 失败: " + err.Error())
		return systemUpgradeRunData{}, err
	}
	systemUpgradeProgress.beginAsset(frontendAssetName, 1, 2)
	frontendData, err := h.downloadAndVerifyAsset(version, frontendAssetName)
	if err != nil {
		systemUpgradeProgress.fail("下载或校验 " + frontendAssetName + " 失败: " + err.Error())
		return systemUpgradeRunData{}, err
	}

	// guardd 资产随版本发布;老版本没有时跳过(不阻断升级)。
	guarddAsset := guarddAssetName()
	var guarddData []byte
	if data, gerr := h.downloadAndVerifyAsset(version, guarddAsset); gerr == nil {
		guarddData = data
	}
	systemUpgradeProgress.set(upgradePhaseWriting, "", "写入新版本文件", 95)

	binaryPath := exec.binaryPath()
	envPath := exec.envPath()
	newWebDir := exec.newWebDir()

	backedUp := make([]string, 0, 2)
	if _, err := exec.backupFile(binaryPath); err != nil {
		return systemUpgradeRunData{}, fmt.Errorf("备份面板二进制失败: %w", err)
	}
	backedUp = append(backedUp, binaryPath)
	if _, err := exec.backupFile(envPath); err != nil {
		return systemUpgradeRunData{}, fmt.Errorf("备份.env失败: %w", err)
	}
	backedUp = append(backedUp, envPath)

	rollback := func() {
		if restoreErr := exec.restoreUpgradeBackups(backedUp...); restoreErr != nil {
			fmt.Fprintf(os.Stderr, "system upgrade rollback failed: %v\n", restoreErr)
		}
		exec.cleanupNewFiles()
	}

	if err := os.MkdirAll(exec.binDir(), 0o755); err != nil {
		return systemUpgradeRunData{}, fmt.Errorf("创建bin目录失败: %w", err)
	}
	if err := writeFileWithMode(exec.newBinaryPath(), backendData, 0o755); err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("写入新二进制失败: %w", err)
	}

	// Extract the frontend tarball (which holds the dist files directly)
	// into web.new; the helper swaps the directories after the panel stops.
	if err := os.RemoveAll(newWebDir); err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("清理临时前端目录失败: %w", err)
	}
	if err := os.MkdirAll(newWebDir, 0o755); err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("创建临时前端目录失败: %w", err)
	}
	tarballPath := newWebDir + ".tar.gz"
	if err := writeFileWithMode(tarballPath, frontendData, 0o600); err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("写入前端包失败: %w", err)
	}
	defer os.Remove(tarballPath)
	if out, err := osexec.CommandContext(ctx, "tar", "-xzf", tarballPath, "-C", newWebDir).CombinedOutput(); err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("解压前端包失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if info, err := os.Stat(filepath.Join(newWebDir, "index.html")); err != nil || info.IsDir() {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("前端包内容无效（缺少 index.html）")
	}

	// 优先交给 guardd:组装 staging(二进制/前端/新 .env),提交切换;
	// 面板重启期间由 guardd 维护进度并自动回滚。
	if guarddAlive() {
		if err := prepareGuarddStaging(exec, version, guarddData); err != nil {
			rollback()
			return systemUpgradeRunData{}, fmt.Errorf("准备升级暂存目录失败: %w", err)
		}
		if err := guarddSubmitSwap(filepath.Join(exec.deployDir, "staging"), version); err == nil {
			return systemUpgradeRunData{
				Version:       version,
				Channel:       channel,
				BackendAsset:  backendAsset,
				FrontendAsset: frontendAssetName,
				HelperUnit:    "guardd",
				Message:       systemUpgradeMessage,
			}, nil
		}
		// guardd 提交失败:清理暂存,回退到 helper 流程。
		_ = os.RemoveAll(filepath.Join(exec.deployDir, "staging"))
	}

	if err := exec.updateEnvVersion(envPath, version); err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("更新版本配置失败: %w", err)
	}

	script, err := exec.helperScript()
	if err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("生成升级脚本失败: %w", err)
	}
	if err := writeFileWithMode(exec.upgradeScriptPath(), []byte(script), 0o755); err != nil {
		rollback()
		return systemUpgradeRunData{}, fmt.Errorf("写入升级脚本失败: %w", err)
	}

	helperUnit := fmt.Sprintf("Elyra-Panel-upgrade-%d", time.Now().Unix())
	startedUnit, err := systemUpgradeStartHelper(ctx, helperUnit, exec.upgradeScriptPath())
	if err != nil {
		rollback()
		return systemUpgradeRunData{}, err
	}

	return systemUpgradeRunData{
		Version:       version,
		Channel:       channel,
		BackendAsset:  backendAsset,
		FrontendAsset: frontendAssetName,
		HelperUnit:    startedUnit,
		Message:       systemUpgradeMessage,
	}, nil
}
