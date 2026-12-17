package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"go-backend/internal/http/response"
)

// failedForward tracks a forward that failed redeployment, for retry.
type failedForward struct {
	id      int64
	forward *forwardRecord
	err     error
}

// githubRepo is where the PANEL's own releases are fetched from.
// Release builds set it to the repository that built them via
// -ldflags "-X go-backend/internal/http/handler.githubRepo=owner/repo".
var githubRepo = "Fyzzp0o0/Elyra"

// githubAgentRepo is where AGENT-line releases (agent-v*) live. The panel
// and agent are separate products and may live in separate repositories;
// release builds inject the real value via
// -ldflags "-X go-backend/internal/http/handler.githubAgentRepo=owner/repo".
var githubAgentRepo = "Fyzzp0o0/Elyra-agent"

const (
	githubAPIBase  = "https://api.github.com"
	githubHTMLBase = "https://github.com"
	upgradeTimeout = 5 * time.Minute
	batchWorkers   = 5

	releaseChannelStable = "stable"
	releaseChannelDev    = "dev"

	defaultGithubProxyEnabled = false
	defaultGithubProxyURL     = "https://gcode.hostcentral.cc"
)

var (
	stableVersionPattern = regexp.MustCompile(`^\d+(?:\.\d+)+$`)
	testKeywordPattern   = regexp.MustCompile(`(?i)(alpha|beta|rc)`)
)

const nodeOnlineRedeployCooldown = 30 * time.Second

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	PublishedAt string `json:"published_at"`
	Prerelease  bool   `json:"prerelease"`
	Draft       bool   `json:"draft"`
}

func normalizeReleaseChannel(channel string) string {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case releaseChannelDev:
		return releaseChannelDev
	default:
		return releaseChannelStable
	}
}

func releaseChannelFromTag(tag string) string {
	normalized := strings.ToLower(strings.TrimSpace(tag))
	if normalized == "" {
		return releaseChannelDev
	}
	if testKeywordPattern.MatchString(normalized) {
		return releaseChannelDev
	}
	if stableVersionPattern.MatchString(normalized) {
		return releaseChannelStable
	}

	return releaseChannelDev
}

func releaseChannelLabel(channel string) string {
	if normalizeReleaseChannel(channel) == releaseChannelDev {
		return "测试版"
	}

	return "正式版"
}

func (h *Handler) getGithubProxyConfig() (enabled bool, proxyURL string) {
	enabled = defaultGithubProxyEnabled
	proxyURL = defaultGithubProxyURL

	if h == nil || h.repo == nil {
		return
	}

	if enabledCfg, err := h.repo.GetConfigByName("github_proxy_enabled"); err == nil && enabledCfg != nil {
		enabled = enabledCfg.Value != "false"
	}

	if urlCfg, err := h.repo.GetConfigByName("github_proxy_url"); err == nil && urlCfg != nil && urlCfg.Value != "" {
		proxyURL = strings.TrimSpace(urlCfg.Value)
		if !strings.HasPrefix(proxyURL, "http://") && !strings.HasPrefix(proxyURL, "https://") {
			proxyURL = "https://" + proxyURL
		}
		proxyURL = strings.TrimSuffix(proxyURL, "/")
	}

	return
}

// buildAgentDownloadURL points at the agent-line repository's releases.
func (h *Handler) buildAgentDownloadURL(version, filename string) string {
	return h.buildDownloadURLFor(githubAgentRepo, version, filename)
}

func (h *Handler) buildDownloadURLFor(repo, version, filename string) string {
	enabled, proxyURL := h.getGithubProxyConfig()
	base := fmt.Sprintf("%s/%s/releases/download/%s/%s", githubHTMLBase, repo, version, filename)

	if enabled {
		return fmt.Sprintf("%s/%s", proxyURL, base)
	}
	return base
}

// Unauthenticated GitHub API calls are limited to 60 an hour per IP, which a
// shared VPS address can use up on its own. Releases are cached, a stale copy
// is served when the API refuses, and the latest stable tag can also be read
// from the github.com "latest" redirect, which isn't rate limited. Setting
// GITHUB_TOKEN raises the API limit to 5000 an hour.
const releaseCacheTTL = 10 * time.Minute

var (
	releaseAPIBase  = githubAPIBase
	releaseHTMLBase = githubHTMLBase

	releaseCacheMu sync.Mutex
	// 面板与 Agent 分属两个仓库:缓存按仓库分键,避免一个仓库的
	// 列表被另一仓库的解析复用(否则 Agent 线解析会"未找到版本")。
	releaseCache = map[string]releaseCacheEntry{}
)

type releaseCacheEntry struct {
	releases []githubRelease
	at       time.Time
}

// fetchGitHubReleases returns the repository's 50 newest releases.
func fetchGitHubReleases() ([]githubRelease, error) {
	return fetchGitHubReleasesFrom(githubRepo)
}

// fetchGitHubReleasesFrom fetches the releases of a specific repository.
func fetchGitHubReleasesFrom(repo string) ([]githubRelease, error) {
	if strings.TrimSpace(repo) == "" {
		repo = githubRepo
	}
	request := func() ([]githubRelease, error) { return requestGitHubReleasesFrom(repo) }
	return cachedGitHubReleases(repo, request)
}

// cachedGitHubReleases serves the per-repository release cache, refreshing
// it with request when it is stale and falling back to the stale copy on
// failure.
func cachedGitHubReleases(repo string, request func() ([]githubRelease, error)) ([]githubRelease, error) {
	releaseCacheMu.Lock()
	defer releaseCacheMu.Unlock()

	if entry, ok := releaseCache[repo]; ok && entry.releases != nil && time.Since(entry.at) < releaseCacheTTL {
		return entry.releases, nil
	}
	releases, err := request()
	if err != nil {
		if entry, ok := releaseCache[repo]; ok && entry.releases != nil {
			return entry.releases, nil
		}
		return nil, err
	}
	releaseCache[repo] = releaseCacheEntry{releases: releases, at: time.Now()}
	return releases, nil
}

func requestGitHubReleases() ([]githubRelease, error) {
	return requestGitHubReleasesFrom(githubRepo)
}

func requestGitHubReleasesFrom(repo string) ([]githubRelease, error) {
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/repos/%s/releases?per_page=50", releaseAPIBase, repo), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token := githubToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求GitHub API失败: %v", err)
	}
	defer resp.Body.Close()

	return decodeGitHubReleases(resp)
}

func decodeGitHubReleases(resp *http.Response) ([]githubRelease, error) {
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if resp.StatusCode == http.StatusTooManyRequests || strings.Contains(strings.ToLower(string(body)), "rate limit") {
			return nil, fmt.Errorf("GitHub API 请求次数超限（未认证每个 IP 每小时 60 次），请稍后再试，或给面板设置环境变量 GITHUB_TOKEN")
		}
		if resp.StatusCode == http.StatusNotFound && githubToken() == "" {
			return nil, fmt.Errorf("GitHub 找不到仓库 %s 的发布（私有仓库需要给面板设置环境变量 GITHUB_TOKEN）", githubRepo)
		}
		return nil, fmt.Errorf("GitHub API返回 %d: %s", resp.StatusCode, string(body))
	}

	var releases []githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("解析GitHub API响应失败: %v", err)
	}

	return releases, nil
}

// latestStableFromRedirect reads the latest release's tag from where
// github.com/<repo>/releases/latest redirects to (…/releases/tag/<tag>).
func latestStableFromRedirect() (string, error) {
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Head(fmt.Sprintf("%s/%s/releases/latest", releaseHTMLBase, githubRepo))
	if err != nil {
		return "", err
	}
	resp.Body.Close()

	location := resp.Header.Get("Location")
	_, tag, found := strings.Cut(location, "/releases/tag/")
	tag = strings.TrimSpace(tag)
	if !found || tag == "" || releaseChannelFromTag(tag) != releaseChannelStable {
		return "", fmt.Errorf("无法从 %q 读取版本号", location)
	}
	return tag, nil
}

func resolveLatestReleaseByChannel(channel string) (string, error) {
	normalizedChannel := normalizeReleaseChannel(channel)
	releases, err := fetchGitHubReleases()
	if err != nil {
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

// agentReleaseTagPattern matches the Agent version line release tags,
// e.g. agent-v1.0.0. The display version is the numeric part.
var agentReleaseTagPattern = regexp.MustCompile(`^agent-v([0-9]+(?:\.[0-9]+)*)$`)

// agentVersionFromTag returns the display version ("1.0.0") for an Agent
// release tag ("agent-v1.0.0").
func agentVersionFromTag(tag string) (string, bool) {
	m := agentReleaseTagPattern.FindStringSubmatch(strings.TrimSpace(tag))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// resolveLatestAgentRelease returns the newest Agent release's tag and
// display version from the releases list.
func resolveLatestAgentRelease() (tag, version string, err error) {
	releases, err := fetchGitHubReleasesFrom(githubAgentRepo)
	if err != nil {
		if normalizedErr := (*string)(nil); normalizedErr != nil {
			_ = normalizedErr
		}
		return "", "", err
	}
	bestTag, bestVersion := "", ""
	for _, r := range releases {
		if r.Draft {
			continue
		}
		v, ok := agentVersionFromTag(r.TagName)
		if !ok {
			continue
		}
		if bestVersion == "" || compareReleaseVersions(bestVersion, v) < 0 {
			bestTag, bestVersion = r.TagName, v
		}
	}
	if bestTag == "" {
		return "", "", errors.New("未找到Agent版本")
	}
	return bestTag, bestVersion, nil
}

func (h *Handler) nodeUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req struct {
		ID      int64  `json:"id"`
		Version string `json:"version"`
		Channel string `json:"channel"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("服务器ID无效"))
		return
	}

	version := strings.TrimSpace(req.Version)
	// 下载用 release tag(agent-vX.Y.Z),展示与回传用显示版本(X.Y.Z)
	releaseTag := version
	if version == "" {
		var err error
		releaseTag, version, err = resolveLatestAgentRelease()
		if err != nil {
			response.WriteJSON(w, response.Err(-2, fmt.Sprintf("获取最新Agent版本失败: %v", err)))
			return
		}
	} else if v, ok := agentVersionFromTag(version); ok {
		// 用户填了完整 tag 形式 agent-vX.Y.Z
		version = v
	} else if !strings.HasPrefix(releaseTag, "agent-v") {
		// 用户填了显示版本 X.Y.Z,组装 tag
		releaseTag = "agent-v" + releaseTag
	}

	// 修复(CROSS-007):版本线门禁——目标 Agent 版本超出当前面板兼容线
	// 时直接拒绝,避免装出面板无法管理的 Agent。
	if err := ensureAgentVersionSupportedByPanel(version); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	downloadURL := h.buildAgentDownloadURL(releaseTag, "gost-{ARCH}")
	checksumURL := h.buildAgentDownloadURL(releaseTag, "gost-{ARCH}.sha256")
	signatureURL := h.buildAgentDownloadURL(releaseTag, "gost-{ARCH}.sha256.sig")

	result, err := h.wsServer.SendCommand(req.ID, "UpgradeAgent", map[string]interface{}{
		"downloadUrl":  downloadURL,
		"checksumUrl":  checksumURL,
		"signatureUrl": signatureURL,
	}, upgradeTimeout)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("升级失败: %v", err)))
		return
	}
	h.markNodePendingUpgradeRedeploy(req.ID)
	// 修复(CROSS-004/T-009):命令 ACK 只代表下载/验签/替换已受理,
	// 是否真正跑在目标版本以重启后握手回报为准,并受总时限约束。
	h.setNodeUpgradeExpectation(req.ID, version)

	response.WriteJSON(w, response.OK(map[string]interface{}{
		"version": version,
		"message": result.Message,
	}))
}

func (h *Handler) nodeBatchUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req struct {
		IDs     []int64 `json:"ids"`
		Version string  `json:"version"`
		Channel string  `json:"channel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if len(req.IDs) == 0 {
		response.WriteJSON(w, response.ErrDefault("ids不能为空"))
		return
	}

	version := strings.TrimSpace(req.Version)
	// 下载用 release tag(agent-vX.Y.Z),展示与回传用显示版本(X.Y.Z)
	releaseTag := version
	if version == "" {
		var err error
		releaseTag, version, err = resolveLatestAgentRelease()
		if err != nil {
			response.WriteJSON(w, response.Err(-2, fmt.Sprintf("获取最新Agent版本失败: %v", err)))
			return
		}
	} else if v, ok := agentVersionFromTag(version); ok {
		// 用户填了完整 tag 形式 agent-vX.Y.Z
		version = v
	} else if !strings.HasPrefix(releaseTag, "agent-v") {
		// 用户填了显示版本 X.Y.Z,组装 tag
		releaseTag = "agent-v" + releaseTag
	}

	// 修复(CROSS-007):版本线门禁(批量同单台)。
	if err := ensureAgentVersionSupportedByPanel(version); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	// 批量与单台一致:Agent 线资产从 Agent 仓库下载,并带发布物验签。
	downloadURL := h.buildAgentDownloadURL(releaseTag, "gost-{ARCH}")
	checksumURL := h.buildAgentDownloadURL(releaseTag, "gost-{ARCH}.sha256")
	signatureURL := h.buildAgentDownloadURL(releaseTag, "gost-{ARCH}.sha256.sig")

	type upgradeResult struct {
		ID      int64  `json:"id"`
		Success bool   `json:"success"`
		Message string `json:"message"`
	}

	results := make([]upgradeResult, len(req.IDs))
	sem := make(chan struct{}, batchWorkers)
	var wg sync.WaitGroup

	for i, id := range req.IDs {
		wg.Add(1)
		go func(index int, nodeID int64) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			result, err := h.wsServer.SendCommand(nodeID, "UpgradeAgent", map[string]interface{}{
				"downloadUrl":  downloadURL,
				"checksumUrl":  checksumURL,
				"signatureUrl": signatureURL,
			}, upgradeTimeout)
			if err != nil {
				results[index] = upgradeResult{ID: nodeID, Success: false, Message: err.Error()}
				return
			}
			h.markNodePendingUpgradeRedeploy(nodeID)
			h.setNodeUpgradeExpectation(nodeID, version)
			results[index] = upgradeResult{ID: nodeID, Success: true, Message: result.Message}
		}(i, id)
	}
	wg.Wait()

	response.WriteJSON(w, response.OK(map[string]interface{}{
		"version": version,
		"results": results,
	}))
}

func (h *Handler) listReleases(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req struct {
		Channel string `json:"channel"`
	}
	if err := decodeJSON(r.Body, &req); err != nil && err != io.EOF {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}

	_ = normalizeReleaseChannel(req.Channel) // 保留参数兼容;Agent 线无 stable/dev 之分

	// 该端点服务节点(Agent)升级的版本下拉:列出 Agent 线的版本。
	releases, err := fetchGitHubReleasesFrom(githubAgentRepo)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("获取Agent版本列表失败: %v", err)))
		return
	}

	type releaseItem struct {
		Version     string `json:"version"`
		Name        string `json:"name"`
		PublishedAt string `json:"publishedAt"`
		Prerelease  bool   `json:"prerelease"`
		Channel     string `json:"channel"`
	}

	items := make([]releaseItem, 0, len(releases))
	for _, r := range releases {
		if r.Draft {
			continue
		}
		tag := strings.TrimSpace(r.TagName)
		if tag == "" {
			continue
		}
		version, ok := agentVersionFromTag(tag)
		if !ok {
			continue
		}
		items = append(items, releaseItem{
			Version:     version,
			Name:        r.Name,
			PublishedAt: r.PublishedAt,
			Prerelease:  false,
			Channel:     releaseChannelStable,
		})
	}

	response.WriteJSON(w, response.OK(items))
}

func (h *Handler) nodeRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req struct {
		ID int64 `json:"id"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("服务器ID无效"))
		return
	}

	result, err := h.wsServer.SendCommand(req.ID, "RollbackAgent", map[string]interface{}{}, 30*time.Second)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("回退失败: %v", err)))
		return
	}

	response.WriteJSON(w, response.OK(map[string]interface{}{
		"message": result.Message,
	}))
}

func (h *Handler) markNodePendingUpgradeRedeploy(nodeID int64) {
	if h == nil || nodeID <= 0 {
		return
	}
	h.upgradeMu.Lock()
	h.pendingUpgradeRedeploy[nodeID] = struct{}{}
	h.upgradeMu.Unlock()
}

func (h *Handler) onNodeOnline(nodeID int64) {
	if h == nil || h.repo == nil || h.wsServer == nil {
		return
	}
	h.notifyNodeOnline(nodeID)
	if node, err := h.getNodeRecord(nodeID); err == nil && (node == nil || node.Status != 1) {
		return // The next connection will resume any pending reconciliation.
	}
	h.clearNodeMigratePending(nodeID)
	// CROSS-001:节点离线期间编辑的协议开关(http/tls/socks)在此补发,
	// 成功后回写 DB 并清除待生效标记。
	h.applyPendingNodeProtocol(nodeID)
	go func() {
		h.reconcileNodeKernels(nodeID)
		// Probe once the kernels are restored: earlier, the node's ports
		// would still look closed.
		h.scheduleNodeReconnectProbe(nodeID)
	}()
	if !h.startNodeOnlineRedeploy(nodeID, time.Now()) {
		return
	}
	defer h.finishNodeOnlineRedeploy(nodeID)

	// A fresh agent needs a full restore. Shared failures remain persisted and
	// are retried by maintenance without restarting acknowledged services.
	h.reconcileSharedNodeRuntime(nodeID)
	if !h.redeployLocalNodeRuntime(nodeID) {
		h.scheduleNodeLocalRuntimeRetry(nodeID)
	} else {
		h.clearNodeLocalRuntimeRetry(nodeID)
	}
}

// Local retries are separate from reconnect reconciliation: a failed local
// forward must not cause every shared listener to be replayed every 30 seconds.
func (h *Handler) scheduleNodeLocalRuntimeRetry(nodeID int64) {
	h.upgradeMu.Lock()
	defer h.upgradeMu.Unlock()
	if h.nodeLocalRuntimeRetryQueued == nil {
		h.nodeLocalRuntimeRetryQueued = make(map[int64]struct{})
	}
	if _, queued := h.nodeLocalRuntimeRetryQueued[nodeID]; queued {
		return
	}
	h.nodeLocalRuntimeRetryQueued[nodeID] = struct{}{}
	time.AfterFunc(nodeOnlineRedeployCooldown, func() {
		h.upgradeMu.Lock()
		_, queued := h.nodeLocalRuntimeRetryQueued[nodeID]
		delete(h.nodeLocalRuntimeRetryQueued, nodeID)
		h.upgradeMu.Unlock()
		if !queued {
			return
		}
		h.retryNodeLocalRuntime(nodeID)
	})
}

func (h *Handler) clearNodeLocalRuntimeRetry(nodeID int64) {
	h.upgradeMu.Lock()
	delete(h.nodeLocalRuntimeRetryQueued, nodeID)
	h.upgradeMu.Unlock()
}

func (h *Handler) retryNodeLocalRuntime(nodeID int64) {
	if h == nil || h.repo == nil || h.wsServer == nil {
		return
	}
	if node, err := h.getNodeRecord(nodeID); err == nil && (node == nil || node.Status != 1) {
		return
	}
	h.upgradeMu.Lock()
	if _, inFlight := h.nodeOnlineRedeploying[nodeID]; inFlight {
		h.upgradeMu.Unlock()
		h.scheduleNodeLocalRuntimeRetry(nodeID)
		return
	}
	if h.nodeOnlineRedeploying == nil {
		h.nodeOnlineRedeploying = make(map[int64]struct{})
	}
	h.nodeOnlineRedeploying[nodeID] = struct{}{}
	h.upgradeMu.Unlock()
	defer h.finishNodeOnlineRedeploy(nodeID)
	if !h.redeployLocalNodeRuntime(nodeID) {
		h.scheduleNodeLocalRuntimeRetry(nodeID)
	} else {
		h.clearNodeLocalRuntimeRetry(nodeID)
	}
}

func (h *Handler) startNodeOnlineRedeploy(nodeID int64, now time.Time) bool {
	if h == nil || nodeID <= 0 {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}

	h.upgradeMu.Lock()
	defer h.upgradeMu.Unlock()
	if h.pendingUpgradeRedeploy == nil {
		h.pendingUpgradeRedeploy = make(map[int64]struct{})
	}
	if h.nodeOnlineRedeployAt == nil {
		h.nodeOnlineRedeployAt = make(map[int64]time.Time)
	}
	if h.nodeOnlineRedeployQueued == nil {
		h.nodeOnlineRedeployQueued = make(map[int64]struct{})
	}
	if h.nodeOnlineRedeploying == nil {
		h.nodeOnlineRedeploying = make(map[int64]struct{})
	}

	_, pendingUpgrade := h.pendingUpgradeRedeploy[nodeID]
	lastRedeployAt := h.nodeOnlineRedeployAt[nodeID]
	_, inFlight := h.nodeOnlineRedeploying[nodeID]
	if fireAt, start := nextNodeOnlineRedeployFireAt(lastRedeployAt, now, pendingUpgrade, inFlight); !start {
		h.queueNodeOnlineRedeployLocked(nodeID, fireAt)
		return false
	}

	delete(h.pendingUpgradeRedeploy, nodeID)
	h.nodeOnlineRedeployAt[nodeID] = now
	h.nodeOnlineRedeploying[nodeID] = struct{}{}
	return true
}

func nextNodeOnlineRedeployFireAt(lastRedeployAt, now time.Time, pendingUpgrade bool, inFlight bool) (time.Time, bool) {
	if now.IsZero() {
		now = time.Now()
	}
	if inFlight {
		fireAt := now.Add(nodeOnlineRedeployCooldown)
		if !lastRedeployAt.IsZero() {
			cooldownAt := lastRedeployAt.Add(nodeOnlineRedeployCooldown)
			if cooldownAt.After(now) {
				fireAt = cooldownAt
			}
		}
		return fireAt, false
	}
	if !pendingUpgrade && !lastRedeployAt.IsZero() && now.Sub(lastRedeployAt) < nodeOnlineRedeployCooldown {
		return lastRedeployAt.Add(nodeOnlineRedeployCooldown), false
	}
	return time.Time{}, true
}

func (h *Handler) queueNodeOnlineRedeployLocked(nodeID int64, fireAt time.Time) {
	if h == nil || nodeID <= 0 {
		return
	}
	if h.nodeOnlineRedeployQueued == nil {
		h.nodeOnlineRedeployQueued = make(map[int64]struct{})
	}
	if _, queued := h.nodeOnlineRedeployQueued[nodeID]; queued {
		return
	}
	if fireAt.IsZero() {
		fireAt = time.Now().Add(nodeOnlineRedeployCooldown)
	}
	delay := time.Until(fireAt)
	if delay < 0 {
		delay = 0
	}
	h.nodeOnlineRedeployQueued[nodeID] = struct{}{}
	time.AfterFunc(delay, func() {
		h.upgradeMu.Lock()
		delete(h.nodeOnlineRedeployQueued, nodeID)
		h.upgradeMu.Unlock()
		h.onNodeOnline(nodeID)
	})
}

func (h *Handler) finishNodeOnlineRedeploy(nodeID int64) {
	if h == nil || nodeID <= 0 {
		return
	}
	h.upgradeMu.Lock()
	delete(h.nodeOnlineRedeploying, nodeID)
	h.upgradeMu.Unlock()
}

func (h *Handler) reconcileSharedNodeRuntime(nodeID int64) bool {
	succeeded := true
	if err := h.reconcilePeerShareResourcesOnNode(nodeID); err != nil {
		fmt.Printf("reconnect shared resource reconciliation failed on node %d: %v\n", nodeID, err)
		succeeded = false
	}
	if err := h.reconcilePeerShareRoleRuntimesOnNode(nodeID); err != nil {
		fmt.Printf("reconnect shared role reconciliation failed on node %d: %v\n", nodeID, err)
		succeeded = false
	}
	return succeeded
}

func (h *Handler) redeployLocalNodeRuntime(nodeID int64) bool {
	tunnelIDs, err := h.repo.ListActiveTunnelIDsByNode(nodeID)
	if err != nil {
		fmt.Printf("post-upgrade redeploy: list tunnels for node %d failed: %v\n", nodeID, err)
		return false
	}
	forwardIDs, err := h.repo.ListForwardIDsByNode(nodeID)
	if err != nil {
		fmt.Printf("post-upgrade redeploy: list forwards for node %d failed: %v\n", nodeID, err)
		return false
	}

	// First pass: deploy everything
	tunnelFailed := make(map[int64]struct{})
	for _, tunnelID := range tunnelIDs {
		if err := h.redeployTunnelAndForwards(tunnelID); err != nil {
			tunnelFailed[tunnelID] = struct{}{}
			fmt.Printf("post-upgrade redeploy: tunnel %d failed on node %d: %v\n", tunnelID, nodeID, err)
		}
	}

	// Collect forwards that failed independently (not skipped due to tunnel failure)
	var failedForwards []failedForward

	for _, forwardID := range forwardIDs {
		forward, getErr := h.getForwardRecord(forwardID)
		if getErr != nil || forward == nil {
			continue
		}
		if _, skipped := tunnelFailed[forward.TunnelID]; skipped {
			continue
		}
		if err := h.syncForwardServices(forward, "UpdateService", true); err != nil {
			failedForwards = append(failedForwards, failedForward{id: forwardID, forward: forward, err: err})
			fmt.Printf("post-upgrade redeploy: forward %d failed on node %d: %v\n", forwardID, nodeID, err)
		}
	}

	// Retry failed items with exponential backoff (max 3 attempts)
	return h.retryFailedRedeploys(nodeID, tunnelFailed, failedForwards)
}

// isRetryableError returns true if the error looks transient and worth retrying.
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	// Skip non-retryable errors: not-found, already-exists, validation errors
	if isNotFoundMessage(msg) {
		return false
	}
	if strings.Contains(msg, "already exists") || strings.Contains(msg, "已存在") {
		return false
	}
	// Everything else (timeout, connection lost, port in use, etc.) is retryable
	return true
}

// retryFailedRedeploys retries failed tunnels and forwards with exponential backoff.
func (h *Handler) retryFailedRedeploys(nodeID int64, tunnelFailed map[int64]struct{}, failedForwards []failedForward) bool {
	if len(tunnelFailed) == 0 && len(failedForwards) == 0 {
		return true
	}

	permanentFailure := false
	const maxRetries = 3
	baseDelay := time.Second

	for attempt := 1; attempt <= maxRetries; attempt++ {
		delay := baseDelay * time.Duration(1<<uint(attempt-1)) // 1s, 2s, 4s
		time.Sleep(delay)

		// Retry failed tunnels
		for tunnelID := range tunnelFailed {
			if err := h.redeployTunnelAndForwards(tunnelID); err == nil {
				delete(tunnelFailed, tunnelID)
				fmt.Printf("post-upgrade redeploy retry: tunnel %d succeeded on node %d (attempt %d)\n", tunnelID, nodeID, attempt)
			} else if !isRetryableError(err) {
				permanentFailure = true
				delete(tunnelFailed, tunnelID) // Preserve failure while avoiding immediate retries.
			} else {
				fmt.Printf("post-upgrade redeploy retry: tunnel %d still failing on node %d (attempt %d): %v\n", tunnelID, nodeID, attempt, err)
			}
		}

		// Retry failed forwards
		var stillFailed []failedForward
		for _, ff := range failedForwards {
			if _, skipped := tunnelFailed[ff.forward.TunnelID]; skipped {
				stillFailed = append(stillFailed, ff) // Tunnel still failed, skip forward
				continue
			}
			if err := h.syncForwardServices(ff.forward, "UpdateService", true); err == nil {
				fmt.Printf("post-upgrade redeploy retry: forward %d succeeded on node %d (attempt %d)\n", ff.id, nodeID, attempt)
			} else if !isRetryableError(err) {
				permanentFailure = true // Keep reconciliation pending for a later reconnect.
			} else {
				stillFailed = append(stillFailed, ff)
				fmt.Printf("post-upgrade redeploy retry: forward %d still failing on node %d (attempt %d): %v\n", ff.id, nodeID, attempt, err)
			}
		}
		failedForwards = stillFailed

		if len(tunnelFailed) == 0 && len(failedForwards) == 0 {
			fmt.Printf("post-upgrade redeploy retry: all items recovered on node %d\n", nodeID)
			return !permanentFailure
		}
	}

	// Final summary
	for tunnelID := range tunnelFailed {
		fmt.Printf("post-upgrade redeploy: tunnel %d permanently failed on node %d after retries\n", tunnelID, nodeID)
	}
	for _, ff := range failedForwards {
		fmt.Printf("post-upgrade redeploy: forward %d permanently failed on node %d after retries\n", ff.id, nodeID)
	}
	return false
}

// 以下为 CROSS-004/T-009 的升级生命周期对称化:
// 1) 总时限——升级命令成功后进入期望窗口,到期未达目标版本即判定失败;
// 2) 成功先于健康恢复——以"agent 重启后握手回报版本==目标版本"为准,而非
//    命令 ACK 即成功;
// 3) 回滚可见——期望窗口内回报旧版本(回滚重启)或到期仍未达标,结果落
//    vite_config upgrade_result_<node>,经 /config/get 可见并留日志。

const defaultUpgradeVerificationBudget = 8 * time.Minute

type upgradeExpectation struct {
	Target    string
	StartedAt time.Time
	Budget    time.Duration
	LastSeen  string
}

// upgradeVerificationBudget lets tests shorten the window; zero means default.
// (构建后置,不参与请求热路径)
func (h *Handler) upgradeVerificationBudget() time.Duration {
	if h != nil && h.testUpgradeBudget > 0 {
		return h.testUpgradeBudget
	}
	return defaultUpgradeVerificationBudget
}

func upgradeResultConfigKey(nodeID int64) string {
	return fmt.Sprintf("upgrade_result_%d", nodeID)
}

func (h *Handler) setNodeUpgradeExpectation(nodeID int64, target string) {
	if h == nil || h.repo == nil || nodeID <= 0 {
		return
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	h.upgradeMu.Lock()
	if h.upgradeExpectations == nil {
		h.upgradeExpectations = make(map[int64]*upgradeExpectation)
	}
	h.upgradeExpectations[nodeID] = &upgradeExpectation{
		Target: target, StartedAt: time.Now(), Budget: h.upgradeVerificationBudget(),
	}
	h.upgradeMu.Unlock()
	budget := h.upgradeVerificationBudget()
	time.AfterFunc(budget, func() { h.checkNodeUpgradeExpectation(nodeID, time.Now(), true) })
}

// reportNodeVersion feeds handshake-reported versions into the expectation
// window (wired via ws.Server.SetNodeVersionUpdateHook).
func (h *Handler) reportNodeVersion(nodeID int64, version string) {
	if h == nil || nodeID <= 0 {
		return
	}
	version = strings.TrimSpace(version)
	h.upgradeMu.Lock()
	exp := h.upgradeExpectations[nodeID]
	if exp != nil {
		exp.LastSeen = version
	}
	h.upgradeMu.Unlock()
	if exp == nil {
		return
	}
	if version == exp.Target {
		h.checkNodeUpgradeExpectation(nodeID, time.Now(), true)
		return
	}
	// 目标未到但已到期(握手晚于总时限):立即判定。
	if time.Since(exp.StartedAt) >= exp.Budget {
		h.checkNodeUpgradeExpectation(nodeID, time.Now(), true)
	}
}

func (h *Handler) checkNodeUpgradeExpectation(nodeID int64, at time.Time, force bool) {
	if h == nil || h.repo == nil {
		return
	}
	h.upgradeMu.Lock()
	exp := h.upgradeExpectations[nodeID]
	if exp == nil {
		h.upgradeMu.Unlock()
		return
	}
	if !force && at.Sub(exp.StartedAt) < exp.Budget {
		// 版本未达标且未到期:继续等待。
		h.upgradeMu.Unlock()
		return
	}
	delete(h.upgradeExpectations, nodeID)
	h.upgradeMu.Unlock()

	status, actual := "ok", exp.Target
	if strings.TrimSpace(exp.LastSeen) != "" && exp.LastSeen != exp.Target {
		// 窗口内回报了其它版本:回滚重启后握手回报旧版本即属此类。
		status, actual = "rolled_back", exp.LastSeen
	} else if exp.LastSeen != exp.Target {
		status, actual = "timeout", exp.LastSeen
	}
	payload, err := json.Marshal(map[string]interface{}{
		"target": exp.Target, "actual": actual, "status": status, "at": at.UnixMilli(),
	})
	if err == nil {
		_ = h.repo.UpsertConfig(upgradeResultConfigKey(nodeID), string(payload), at.UnixMilli())
	}
	if status != "ok" {
		log.Printf("⚠️ upgrade verification failed node_id=%d status=%s target=%s actual=%s", nodeID, status, exp.Target, actual)
	}
}
