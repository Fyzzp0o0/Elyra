package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"go-backend/internal/http/client"
	"go-backend/internal/http/response"
)

func resolveRemoteNodeAddresses(serverIP, serverIPV4, serverIPV6 string) (primaryIP, v4, v6 string) {
	primaryIP = strings.TrimSpace(serverIP)
	v4 = strings.TrimSpace(serverIPV4)
	v6 = strings.Trim(strings.TrimSpace(serverIPV6), "[]")
	if trimmed := strings.Trim(primaryIP, "[]"); trimmed != "" {
		if addr, err := netip.ParseAddr(trimmed); err == nil {
			if addr.Is4() && v4 == "" {
				v4 = addr.String()
			} else if addr.Is6() && !addr.Is4In6() && v6 == "" {
				v6 = addr.String()
			}
		}
	}
	if primaryIP == "" {
		if v4 != "" {
			primaryIP = v4
		} else if v6 != "" {
			primaryIP = v6
		}
	}
	return primaryIP, v4, v6
}

type nodeImportRequest struct {
	RemoteURL string `json:"remoteUrl"`
	Token     string `json:"token"`
}

func (h *Handler) nodeImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("Invalid method"))
		return
	}

	var req nodeImportRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("Invalid JSON"))
		return
	}

	if req.RemoteURL == "" || req.Token == "" {
		response.WriteJSON(w, response.ErrDefault("Remote URL and Token are required"))
		return
	}
	rURL, err := url.Parse(req.RemoteURL)
	if err != nil || (rURL.Scheme != "http" && rURL.Scheme != "https") {
		response.WriteJSON(w, response.ErrDefault("Invalid Remote URL format"))
		return
	}
	if err := IsSafeRemoteAddr(rURL.Host); err != nil {
		response.WriteJSON(w, response.Err(403, "禁止将远程服务器地址设置为内部网络"))
		return
	}

	domainCfg, _ := h.repo.GetConfigByName("panel_domain")
	localDomain := ""
	if domainCfg != nil {
		localDomain = domainCfg.Value
	}

	fc := client.NewFederationClient()
	info, err := fc.Connect(req.RemoteURL, req.Token, localDomain)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, "Failed to connect: "+err.Error()))
		return
	}

	// Prepare config json for local storage (metadata about limits)
	configData := map[string]interface{}{
		"shareId":        info.ShareID,
		"maxBandwidth":   info.MaxBandwidth,
		"currentFlow":    info.CurrentFlow,
		"expiryTime":     info.ExpiryTime,
		"portRangeStart": info.PortRangeStart,
		"portRangeEnd":   info.PortRangeEnd,
	}
	configBytes, _ := json.Marshal(configData)

	portRange := "0"
	if info.PortRangeStart > 0 && info.PortRangeEnd >= info.PortRangeStart {
		portRange = fmt.Sprintf("%d-%d", info.PortRangeStart, info.PortRangeEnd)
	}

	inx := h.repo.NextIndex("node")
	now := time.Now().UnixMilli()
	primaryIP, serverIPV4, serverIPV6 := resolveRemoteNodeAddresses(info.ServerIP, info.ServerIPV4, info.ServerIPV6)

	if err = h.repo.CreateRemoteNode(
		fmt.Sprintf("%s (Remote)", info.NodeName),
		randomToken(16),
		primaryIP,
		serverIPV4,
		serverIPV6,
		strings.TrimSpace(info.ExtraIPs),
		portRange,
		now,
		info.Status,
		inx,
		req.RemoteURL,
		req.Token,
		string(configBytes),
	); err != nil {
		response.WriteJSON(w, response.Err(-2, "Database error: "+err.Error()))
		return
	}

	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) federationTunnelCreate(w http.ResponseWriter, r *http.Request) {
	// 分享端口能力已剥离(依赖 type=1 隧道);接口保留但直接拒绝,
	// 供旧消费端得到明确错误。
	response.WriteJSON(w, response.Err(403, "分享端口功能已移除"))
}

func (h *Handler) syncRemoteNodeStatuses(items []map[string]interface{}) {
	// 修复(ELYRA-032):每次 nodeList 都并发探测全部远程节点(单次最长
	// 5s/节点),对远程面板构成重复负载。结果按 URL 缓存 15s,窗口内
	// 的列表刷新直接复用,离线远程也不再拖满每次请求的超时。
	now := time.Now()
	cached := make(map[string]remoteStatusCache, len(items))
	remoteStatusMu.Lock()
	for url, v := range remoteStatusCacheStore {
		if now.Sub(v.at) < remoteStatusCacheTTL {
			cached[url] = v
		}
	}
	remoteStatusMu.Unlock()

	type remoteEntry struct {
		index       int
		remoteURL   string
		remoteToken string
	}

	var remotes []remoteEntry
	for i, item := range items {
		isRemote, _ := item["isRemote"].(int)
		if isRemote != 1 {
			continue
		}
		url, _ := item["remoteUrl"].(string)
		token, _ := item["remoteToken"].(string)
		url = strings.TrimSpace(url)
		token = strings.TrimSpace(token)
		if url == "" || token == "" {
			continue
		}
		remotes = append(remotes, remoteEntry{index: i, remoteURL: url, remoteToken: token})
	}
	if len(remotes) == 0 {
		return
	}

	localDomain := h.federationLocalDomain()
	fc := client.NewFederationClientWithTimeout(5 * time.Second)

	type syncResult struct {
		index     int
		status    int
		syncError string
	}

	results := make([]syncResult, len(remotes))
	probed := make(map[int]string, len(remotes))
	var wg sync.WaitGroup
	for i, entry := range remotes {
		if v, ok := cached[entry.remoteURL]; ok {
			items[entry.index]["status"] = v.status
			if v.syncError != "" {
				items[entry.index]["syncError"] = v.syncError
			}
			continue
		}
		probed[i] = entry.remoteURL
		wg.Add(1)
		go func(idx int, e remoteEntry) {
			defer wg.Done()
			info, err := fc.Connect(e.remoteURL, e.remoteToken, localDomain)
			if err != nil {
				errMsg := err.Error()
				if strings.Contains(errMsg, "401") || strings.Contains(errMsg, "Invalid token") || strings.Contains(errMsg, "Unauthorized") {
					results[idx] = syncResult{index: e.index, status: 0, syncError: "provider_share_deleted"}
				} else if strings.Contains(errMsg, "403") || strings.Contains(errMsg, "Share is disabled") {
					results[idx] = syncResult{index: e.index, status: 0, syncError: "provider_share_disabled"}
				} else if strings.Contains(errMsg, "Share expired") {
					results[idx] = syncResult{index: e.index, status: 0, syncError: "provider_share_expired"}
				} else {
					results[idx] = syncResult{index: e.index, status: 0, syncError: errMsg}
				}
			} else {
				results[idx] = syncResult{index: e.index, status: info.Status, syncError: ""}
			}
		}(i, entry)
	}
	wg.Wait()

	for i, r := range results {
		remoteURL, ok := probed[i]
		if !ok {
			continue
		}
		items[r.index]["status"] = r.status
		if r.syncError != "" {
			items[r.index]["syncError"] = r.syncError
		}
		remoteStatusMu.Lock()
		remoteStatusCacheStore[remoteURL] = remoteStatusCache{status: r.status, syncError: r.syncError, at: now}
		remoteStatusMu.Unlock()
	}
}

// remoteStatusCache 缓存远程节点探测结果(ELYRA-032)。
type remoteStatusCache struct {
	status    int
	syncError string
	at        time.Time
}

const remoteStatusCacheTTL = 15 * time.Second

var (
	remoteStatusMu         sync.Mutex
	remoteStatusCacheStore = make(map[string]remoteStatusCache)
)

func (h *Handler) cleanupPeerShareRuntimes(shareID int64) error {
	if h == nil || h.repo == nil || shareID <= 0 {
		return nil
	}
	if err := h.releasePeerShareResources(shareID); err != nil {
		return err
	}
	runtimes, err := h.repo.ListActivePeerShareRuntimesByShareID(shareID)
	if err != nil {
		return err
	}
	var cleanupErr error
	for i := range runtimes {
		if err := h.releasePeerShareRuntime(&runtimes[i]); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	return cleanupErr
}

func (h *Handler) cleanupFederationTunnels(shareID int64) {
	if h == nil || h.repo == nil || shareID <= 0 {
		return
	}
	namePrefix := fmt.Sprintf("Share-%d-Port-", shareID)
	tunnelIDs, err := h.repo.ListTunnelIDsByNamePrefix(namePrefix)
	if err != nil || len(tunnelIDs) == 0 {
		return
	}

	for _, tid := range tunnelIDs {
		_ = h.deleteTunnelByID(tid)
	}
}
