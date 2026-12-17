package handler

import (
	"encoding/json"
	"fmt"
	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
	"log"
	"net/http"
	"strings"
	"time"
)

type inboundView struct {
	ID           int64  `json:"id"`
	KernelID     int64  `json:"kernelId"`
	KernelType   string `json:"kernelType"`
	KernelStatus string `json:"kernelStatus"`
	External     bool   `json:"external"`
	// ImportedSummary / ImportedParams describe imported nodes, whose
	// parameters live in the stored proxy rather than the kernel fields.
	ImportedSummary  string             `json:"importedSummary,omitempty"`
	ImportedParams   [][2]string        `json:"importedParams,omitempty"`
	NodeID           int64              `json:"nodeId"`
	NodeName         string             `json:"nodeName"`
	NodeServerIP     string             `json:"nodeServerIp"`
	Name             string             `json:"name"`
	Protocol         string             `json:"protocol"`
	Listen           string             `json:"listen"`
	Port             int                `json:"port"`
	Network          string             `json:"network"`
	Settings         kernel.Settings    `json:"settings"`
	Transport        kernel.Transport   `json:"transport"`
	Security         kernelSecurityView `json:"security"`
	Extra            string             `json:"extra"`
	ShareAddressMode string             `json:"shareAddressMode"`
	ShareAddress     string             `json:"shareAddress"`
	ShareHost        string             `json:"shareHost"`
	SharePort        int                `json:"sharePort"`
	MuxPort          int                `json:"muxPort,omitempty"`
	Remark           string             `json:"remark"`
	RelayOnly        bool               `json:"relayOnly"`
	RelayCount       int                `json:"relayCount"`
	AcceptProxy      bool               `json:"acceptProxyProtocol"`
	Whitelist        bool               `json:"relayWhitelist"`
	WhitelistExtra   string             `json:"whitelistExtra"`
	Enabled          bool               `json:"enabled"`
	UploadBytes      int64              `json:"uploadBytes"`
	DownloadBytes    int64              `json:"downloadBytes"`
	CreatedTime      int64              `json:"createdTime"`
	UpdatedTime      int64              `json:"updatedTime"`
	// Probe is the last reachability check made from the panel server.
	Probe *reachProbe `json:"probe,omitempty"`
	// SourceID / SourceName: the remote subscription it came from.
	SourceID   int64  `json:"sourceId,omitempty"`
	SourceName string `json:"sourceName,omitempty"`
	// OutboundID is the inbound this one's traffic is chained through (0 =
	// direct); OutboundMissing flags a target that was deleted.
	OutboundID      int64  `json:"outboundId"`
	OutboundName    string `json:"outboundName,omitempty"`
	OutboundMissing bool   `json:"outboundMissing,omitempty"`
	// SplitRules are the inbound's 分流 rules.
	SplitRules []kernel.SplitRule `json:"splitRules"`
	// DefaultBlock: what no 分流 rule matched is dropped.
	DefaultBlock bool `json:"defaultBlock"`
	// RateUpMbps / RateDownMbps: the inbound's speed limits, 0 = none.
	RateUpMbps         int      `json:"rateUpMbps"`
	RateDownMbps       int      `json:"rateDownMbps"`
	OutboundIPStrategy string   `json:"outboundIpStrategy"`
	Tags               []string `json:"tags"`
}

// kernelSecurityView hides the self-signed private material and DNS API
// credentials from list output; saving without them keeps the stored ones.

type inboundRequest struct {
	OutboundIPStrategy  *string            `json:"outboundIpStrategy"`
	ID                  int64              `json:"id"`
	NodeID              int64              `json:"nodeId"`
	KernelType          string             `json:"kernelType"`
	Name                string             `json:"name"`
	Protocol            string             `json:"protocol"`
	Listen              string             `json:"listen"`
	Port                int                `json:"port"`
	Settings            kernel.Settings    `json:"settings"`
	Transport           kernel.Transport   `json:"transport"`
	Security            kernel.Security    `json:"security"`
	Extra               string             `json:"extra"`
	ShareAddressMode    *string            `json:"shareAddressMode"`
	ShareHost           string             `json:"shareHost"`
	SharePort           int                `json:"sharePort"`
	Remark              string             `json:"remark"`
	RelayOnly           bool               `json:"relayOnly"`
	AcceptProxyProtocol bool               `json:"acceptProxyProtocol"`
	RelayWhitelist      bool               `json:"relayWhitelist"`
	WhitelistExtra      string             `json:"whitelistExtra"`
	OutboundID          int64              `json:"outboundId"`
	SplitRules          []kernel.SplitRule `json:"splitRules"`
	// DefaultBlock, RateUpMbps, RateDownMbps: absent keeps the stored value.
	DefaultBlock *bool `json:"defaultBlock"`
	RateUpMbps   *int  `json:"rateUpMbps"`
	RateDownMbps *int  `json:"rateDownMbps"`
	Enabled      *bool `json:"enabled"`
}

// ---- conversion ----

func inboundFromModel(row model.NodeInbound) (kernel.Inbound, error) {
	in := kernel.Inbound{ID: row.ID, Protocol: row.Protocol, Listen: row.Listen, Port: row.Port,
		AcceptProxyProtocol: row.AcceptProxyProtocol == 1, OutboundIPStrategy: row.OutboundIPStrategy}
	if err := unmarshalOptional(row.Settings, &in.Settings); err != nil {
		return in, fmt.Errorf("入站 %d settings 损坏: %v", row.ID, err)
	}
	if err := unmarshalOptional(row.Transport, &in.Transport); err != nil {
		return in, fmt.Errorf("入站 %d transport 损坏: %v", row.ID, err)
	}
	if err := unmarshalOptional(row.Security, &in.Security); err != nil {
		return in, fmt.Errorf("入站 %d security 损坏: %v", row.ID, err)
	}
	if strings.TrimSpace(row.Extra) != "" {
		in.Extra = json.RawMessage(row.Extra)
	}
	return in, nil
}

func unmarshalOptional(raw string, out interface{}) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), out)
}

func applyInboundToModel(in kernel.Inbound, row *model.NodeInbound) error {
	settings, err := json.Marshal(in.Settings)
	if err != nil {
		return err
	}
	transport, err := json.Marshal(in.Transport)
	if err != nil {
		return err
	}
	security, err := json.Marshal(in.Security)
	if err != nil {
		return err
	}
	row.Protocol = in.Protocol
	row.Listen = in.Listen
	row.Port = in.Port
	row.Settings = string(settings)
	row.Transport = string(transport)
	row.Security = string(security)
	row.Extra = string(in.Extra)
	row.OutboundIPStrategy = in.OutboundIPStrategy
	return nil
}

// ---- kernel endpoints ----

func (h *Handler) inboundList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	kernels, err := h.repo.ListNodeKernels(0)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	relays, err := h.repo.ListInboundRelays(0)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	relayCounts := make(map[int64]int)
	for _, rel := range relays {
		relayCounts[rel.InboundID]++
	}
	kernelByID := make(map[int64]model.NodeKernel, len(kernels))
	for _, k := range kernels {
		kernelByID[k.ID] = k
	}
	nodes := make(map[int64]*model.Node)
	sourceNames := map[int64]string{}
	if sources, err := h.repo.ListRemoteSources(); err == nil {
		for _, s := range sources {
			sourceNames[s.ID] = s.Name
		}
	}
	names := make(map[int64]string, len(rows))
	for _, row := range rows {
		names[row.ID] = row.Name
	}
	views := make([]inboundView, 0, len(rows))
	for _, row := range rows {
		in, err := inboundFromModel(row)
		if err != nil {
			log.Printf("kernel: %v", err)
		}
		node, ok := nodes[row.NodeID]
		if !ok {
			node, _ = h.repo.GetNodeByID(row.NodeID)
			nodes[row.NodeID] = node
		}
		k := kernelByID[row.KernelID]
		v := inboundView{
			ID:                 row.ID,
			KernelID:           row.KernelID,
			KernelType:         k.KernelType,
			KernelStatus:       kernelStatusOnNode(k.Status, node),
			External:           isExternalInbound(&row),
			NodeID:             row.NodeID,
			Name:               row.Name,
			Protocol:           row.Protocol,
			Listen:             row.Listen,
			Port:               row.Port,
			Network:            in.NetworkOn(k.KernelType),
			Settings:           in.Settings,
			Transport:          in.Transport,
			Security:           kernelSecurityView{Security: in.Security, ACMEDNSSet: in.Security.ACMEDNSKey != ""},
			Extra:              row.Extra,
			ShareHost:          row.ShareHost,
			ShareAddressMode:   inboundShareMode(&row),
			SharePort:          row.SharePort,
			MuxPort:            row.MuxPort,
			Remark:             row.Remark,
			RelayOnly:          row.RelayOnly == 1,
			RelayCount:         relayCounts[row.ID],
			AcceptProxy:        row.AcceptProxyProtocol == 1,
			Whitelist:          row.RelayWhitelist == 1,
			WhitelistExtra:     row.WhitelistExtra,
			Enabled:            row.Enabled == 1,
			UploadBytes:        row.UploadBytes,
			DownloadBytes:      row.DownloadBytes,
			CreatedTime:        row.CreatedTime,
			UpdatedTime:        row.UpdatedTime,
			SourceID:           row.SourceID,
			SourceName:         sourceNames[row.SourceID],
			OutboundID:         row.OutboundID,
			SplitRules:         rowSplitRules(row),
			DefaultBlock:       row.DefaultBlock == 1,
			RateUpMbps:         row.RateUpMbps,
			RateDownMbps:       row.RateDownMbps,
			OutboundIPStrategy: row.OutboundIPStrategy,
			Tags:               splitTags(row.Tags),
		}
		v.ShareAddress = inboundShareAddress(&row, nodes[row.NodeID])
		if v.SplitRules == nil {
			v.SplitRules = []kernel.SplitRule{}
		}
		if row.OutboundID != 0 {
			name, ok := names[row.OutboundID]
			v.OutboundName, v.OutboundMissing = name, !ok
		}
		if node != nil {
			v.NodeName = node.Name
			v.NodeServerIP = node.ServerIP
		}
		if p := importedProxy(&row); p != nil {
			v.ImportedSummary = kernel.DescribeProxy(p)
			v.ImportedParams = kernel.ProxyParams(p)
			v.Extra = ""
		}
		v.Probe = h.inboundProbeView(&row)
		views = append(views, v)
	}
	response.WriteJSON(w, response.OK(views))
}

// inboundUpdateOrder persists a manual drag order for the inbound list.

// inboundUpdateOrder persists a manual drag order for the inbound list.
func (h *Handler) inboundUpdateOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		Inbounds []struct {
			ID  int64 `json:"id"`
			Inx int   `json:"inx"`
		} `json:"inbounds"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	for _, n := range req.Inbounds {
		if n.ID <= 0 {
			continue
		}
		_ = h.repo.UpdateInboundOrder(n.ID, n.Inx)
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) inboundCreate(w http.ResponseWriter, r *http.Request) {
	h.inboundSave(w, r, false)
}

func (h *Handler) inboundUpdate(w http.ResponseWriter, r *http.Request) {
	h.inboundSave(w, r, true)
}

func (h *Handler) inboundSave(w http.ResponseWriter, r *http.Request, update bool) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req inboundRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 100 {
		response.WriteJSON(w, response.ErrDefault("名称不能为空且不超过 100 字"))
		return
	}
	req.ShareHost = strings.TrimSpace(req.ShareHost)
	if len(req.ShareHost) > 255 {
		response.WriteJSON(w, response.ErrDefault("分享地址过长"))
		return
	}

	now := time.Now().UnixMilli()
	var row model.NodeInbound
	var k *model.NodeKernel
	if update {
		existing, err := h.repo.GetNodeInbound(req.ID)
		if err != nil || existing == nil {
			response.WriteJSON(w, response.ErrDefault("节点服务不存在"))
			return
		}
		row = *existing
		if isExternalInbound(&row) {
			response.WriteJSON(w, response.ErrDefault("导入的节点请在“编辑”里修改地址和密码"))
			return
		}
		k, err = h.repo.GetNodeKernel(row.KernelID)
		if err != nil || k == nil {
			response.WriteJSON(w, response.ErrDefault("内核不存在"))
			return
		}
		// Keep secrets the client did not resend (the list hides PEM).
		old, _ := inboundFromModel(row)
		if old.Protocol == kernel.ProtocolShadowsocks && kernel.SS2022KeyLen(old.Settings.Method) > 0 {
			method := strings.TrimSpace(req.Settings.Method)
			if method == "" {
				method = kernel.DefaultSSMethod
			}
			wasMetered := old.Settings.SSSubscriptionUsers
			isMetered := req.Settings.SSSubscriptionUsers && kernel.SS2022KeyLen(method) > 0 &&
				strings.EqualFold(strings.TrimSpace(req.Protocol), kernel.ProtocolShadowsocks)
			switch {
			case wasMetered && isMetered && method == old.Settings.Method && strings.TrimSpace(req.Settings.Password) == "":
				req.Settings.Password = old.Settings.Password
			case wasMetered != isMetered && strings.TrimSpace(req.Settings.Password) == old.Settings.Password:
				req.Settings.Password = ""
			}
		}
		if req.Security.Type == old.Security.Type && req.Security.CertMode == old.Security.CertMode &&
			req.Security.CertPEM == "" && req.Security.KeyPEM == "" {
			req.Security.CertPEM, req.Security.KeyPEM = old.Security.CertPEM, old.Security.KeyPEM
		}
		if req.Security.CertMode == kernel.CertModeACME && req.Security.ACMEDNS == old.Security.ACMEDNS &&
			req.Security.ACMEDNSKey == "" && req.Security.ACMEDNSSecret == "" {
			req.Security.ACMEDNSKey, req.Security.ACMEDNSSecret = old.Security.ACMEDNSKey, old.Security.ACMEDNSSecret
		}
	} else {
		if _, err := h.kernelNodeEligible(req.NodeID); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		var err error
		k, err = h.repo.GetNodeKernelByType(req.NodeID, strings.ToLower(strings.TrimSpace(req.KernelType)))
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		if k == nil {
			response.WriteJSON(w, response.ErrDefault("请先在该服务器安装内核"))
			return
		}
		row = model.NodeInbound{KernelID: k.ID, NodeID: k.NodeID, CreatedTime: now, Enabled: 1}
	}

	mode := inboundShareMode(&row)
	if req.ShareAddressMode != nil {
		mode = strings.TrimSpace(*req.ShareAddressMode)
	}
	if req.ShareAddressMode == nil {
		if req.ShareHost != "" {
			mode = "custom"
		} else if mode == "custom" {
			mode = "auto"
		}
	}
	node, err := h.repo.GetNodeByID(row.NodeID)
	if err != nil || node == nil {
		response.WriteJSON(w, response.ErrDefault("服务器不存在"))
		return
	}
	if err := validateShareAddress(mode, req.ShareHost, node); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if req.SharePort < 0 || req.SharePort > 65535 {
		response.WriteJSON(w, response.ErrDefault("分享端口必须在 1-65535 之间（0 表示与监听端口一致）"))
		return
	}
	if req.RateUpMbps != nil || req.RateDownMbps != nil {
		up, down := row.RateUpMbps, row.RateDownMbps
		if req.RateUpMbps != nil {
			up = *req.RateUpMbps
		}
		if req.RateDownMbps != nil {
			down = *req.RateDownMbps
		}
		if err := validateInboundRates(node, up, down); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		row.RateUpMbps, row.RateDownMbps = up, down
	}
	row.ShareAddressMode = mode
	if mode != "custom" {
		req.ShareHost = ""
	}

	in := kernel.Inbound{
		OutboundIPStrategy: row.OutboundIPStrategy,
		ID:                 row.ID,
		Protocol:           req.Protocol,
		Listen:             req.Listen,
		Port:               req.Port,
		Settings:           req.Settings,
		Transport:          req.Transport,
		Security:           req.Security,
		Extra:              json.RawMessage(strings.TrimSpace(req.Extra)),

		AcceptProxyProtocol: req.AcceptProxyProtocol,
	}
	if req.OutboundIPStrategy != nil {
		in.OutboundIPStrategy = *req.OutboundIPStrategy
	}
	if err := validateOutboundIPVersion(k.KernelType, k.Version, in.OutboundIPStrategy); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	allowExtra, err := kernel.ParseAllowList(req.WhitelistExtra)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if in.Port == 0 {
		port, err := h.pickFreeInboundPort(row.NodeID, row.ID)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		in.Port = port
	}
	if err := kernel.Normalize(k.KernelType, &in); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	mux, err := h.repo.GetNodePortMux(row.NodeID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	wasMuxed := update && row.MuxPort > 0
	willMux := inboundEligibleForMux(in, k.KernelType, mux)
	if req.RelayWhitelist && !willMux && strings.TrimSpace(node.NftError) != "" {
		// The agent stops a whitelisted kernel it cannot protect via nftables.
		response.WriteJSON(w, response.ErrDefault("该服务器无法使用入站白名单："+node.NftError))
		return
	}
	if in.Settings.SSSubscriptionUsers {
		if strings.TrimSpace(node.NftError) != "" {
			response.WriteJSON(w, response.ErrDefault("SS 订阅独立密码需要服务器支持流量计数："+node.NftError))
			return
		}
		if update {
			if msg := h.chainInUseMessage(&row); msg != "" {
				response.WriteJSON(w, response.ErrDefault(msg))
				return
			}
		}
	}
	if in.Security.CertMode == kernel.CertModeACME && versionBelow(k.Version, 1, 14) {
		response.WriteJSON(w, response.ErrDefault(fmt.Sprintf("自动申请证书需要 sing-box 1.14 及以上，服务器安装的是 %s", k.Version)))
		return
	}
	row.OutboundIPStrategy = in.OutboundIPStrategy
	prevTargets := outboundTargets(row)
	if err := h.setInboundRouting(&row, k.KernelType, k.Version, req.OutboundID, req.SplitRules, req.DefaultBlock); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if in.Protocol == kernel.ProtocolSnell && k.KernelType == kernel.TypeSingbox && versionBelow(k.Version, 1, 14) {
		response.WriteJSON(w, response.ErrDefault(fmt.Sprintf("sing-box 内置 Snell 需要 1.14 及以上，服务器安装的是 %s", k.Version)))
		return
	}
	if in.Protocol == kernel.ProtocolSnell && k.KernelType == kernel.TypeSnell {
		if err := snellServes(k.Version, in.Settings.SnellVersion); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	if msg, err := h.inboundPortConflict(row.NodeID, k.KernelType, in, row.ID); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	} else if msg != "" {
		response.WriteJSON(w, response.ErrDefault(msg))
		return
	}

	if err := applyInboundToModel(in, &row); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if willMux {
		if row.MuxPort <= 0 || row.MuxPort == in.Port || row.MuxPort == in.Settings.BackendPort {
			mp, err := h.pickFreeMuxPort(row.NodeID, row.ID, in.Port, in.Settings.BackendPort)
			if err != nil {
				response.WriteJSON(w, response.ErrDefault(err.Error()))
				return
			}
			row.MuxPort = mp
		}
	} else {
		row.MuxPort = 0
	}
	row.Name = req.Name
	row.ShareHost = req.ShareHost
	row.SharePort = req.SharePort
	row.Remark = strings.TrimSpace(req.Remark)
	prevAcceptProxy := row.AcceptProxyProtocol
	row.RelayOnly = boolToInt(req.RelayOnly)
	row.AcceptProxyProtocol = boolToInt(req.AcceptProxyProtocol)
	if row.AcceptProxyProtocol == 1 {
		// Clients cannot speak PROXY protocol, so direct access stops working.
		row.RelayOnly = 1
	}
	row.RelayWhitelist = boolToInt(req.RelayWhitelist)
	row.WhitelistExtra = strings.Join(allowExtra, ", ")
	if req.Enabled != nil {
		row.Enabled = boolToInt(*req.Enabled)
	}
	row.UpdatedTime = now

	if update {
		err = h.repo.SaveNodeInbound(&row)
	} else {
		err = h.repo.CreateNodeInbound(&row)
	}
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	var warnings []string
	if update && prevAcceptProxy != row.AcceptProxyProtocol {
		warnings = h.syncRelayProxyProtocol(row)
	}
	if err := h.applyKernel(k.ID, false); err != nil {
		warnings = append([]string{"下发到服务器失败: " + err.Error()}, warnings...)
	}
	if willMux || wasMuxed {
		if err := h.syncNodePortMuxIfEnabled(row.NodeID); err != nil {
			warnings = append(warnings, "下发端口复用配置失败: "+err.Error())
		}
	}
	if update {
		warnings = append(warnings, h.applyChainReferrers(row.ID)...)
	}
	warnings = append(warnings, h.applyChangedTargets(prevTargets, row)...)
	if len(warnings) > 0 {
		response.WriteJSON(w, response.R{Code: 0, Msg: "已保存，但" + strings.Join(warnings, "；"), TS: now, Data: map[string]interface{}{"id": row.ID}})
		return
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{"id": row.ID}))
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (h *Handler) inboundDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    int64 `json:"id"`
		Purge bool  `json:"purge"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	id := req.ID
	if id <= 0 {
		response.WriteJSON(w, response.ErrDefault("参数错误"))
		return
	}
	row, err := h.repo.GetNodeInbound(id)
	if err != nil || row == nil {
		response.WriteJSON(w, response.ErrDefault("节点服务不存在"))
		return
	}
	if msg := h.chainInUseMessage(row); msg != "" {
		response.WriteJSON(w, response.ErrDefault(msg))
		return
	}
	// purge 不传(默认)归档到回收站:入站完整配置(settings 含 UUID、
	// 传输/安全/分享地址/白名单)+ 计数器 + 中继引用可恢复。
	// 外部订阅导入的入站(source_id>0)会被源刷新重建,不做归档。
	if isExternalInbound(row) || req.Purge {
		h.removeInboundRelays(id)
		if err := h.repo.DeleteNodeInbound(id); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
	} else {
		if _, err := h.repo.ArchiveInboundCascade(id, "delete"); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
	}
	for _, target := range outboundTargets(*row) {
		h.applyWhitelistedTarget(target)
	}
	if isExternalInbound(row) {
		response.WriteJSON(w, response.OKEmpty())
		return
	}
	var warnings []string
	if err := h.applyKernel(row.KernelID, false); err != nil {
		warnings = append(warnings, "下发到服务器失败: "+err.Error())
	}
	if row.MuxPort > 0 {
		if err := h.syncNodePortMuxIfEnabled(row.NodeID); err != nil {
			warnings = append(warnings, "更新端口复用失败: "+err.Error())
		}
	}
	if len(warnings) > 0 {
		response.WriteJSON(w, response.R{Code: 0, Msg: "已删除，但" + strings.Join(warnings, "；"), TS: time.Now().UnixMilli()})
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

// inboundBatchDelete removes several inbounds and their relays, then pushes
// each affected kernel's config once instead of once per inbound.

// inboundBatchDelete removes several inbounds and their relays, then pushes
// each affected kernel's config once instead of once per inbound.
func (h *Handler) inboundBatchDelete(w http.ResponseWriter, r *http.Request) {
	ids := idsFromBody(r, w)
	if ids == nil {
		return
	}
	s := 0
	f := 0
	failures := make([]batchFailureDetail, 0)
	var targetIDs []int64
	kernelIDs := make([]int64, 0)
	seenKernel := make(map[int64]bool)
	muxNodeIDs := make(map[int64]bool)
	for _, id := range ids {
		row, err := h.repo.GetNodeInbound(id)
		if err != nil || row == nil {
			f++
			failures = appendBatchFailureReason(failures, id, "", "节点服务不存在")
			continue
		}
		if msg := h.chainInUseMessage(row); msg != "" && !batchDeletesReferrers(ids, h.chainReferrers(id)) {
			f++
			failures = appendBatchFailureReason(failures, id, row.Name, msg)
			continue
		}
		h.removeInboundRelays(id)
		if err := h.repo.DeleteNodeInbound(id); err != nil {
			f++
			failures = appendBatchFailure(failures, id, row.Name, err)
			continue
		}
		s++
		if !isExternalInbound(row) {
			if !seenKernel[row.KernelID] {
				seenKernel[row.KernelID] = true
				kernelIDs = append(kernelIDs, row.KernelID)
			}
			if row.MuxPort > 0 {
				muxNodeIDs[row.NodeID] = true
			}
		}
		targetIDs = append(targetIDs, outboundTargets(*row)...)
	}
	msg := "操作成功"
	for _, kernelID := range kernelIDs {
		if err := h.applyKernel(kernelID, false); err != nil {
			msg = "已删除，但下发到服务器失败: " + err.Error()
		}
	}
	for nodeID := range muxNodeIDs {
		if err := h.syncNodePortMuxIfEnabled(nodeID); err != nil {
			msg = "已删除，但更新端口复用失败: " + err.Error()
		}
	}
	for _, targetID := range targetIDs {
		h.applyWhitelistedTarget(targetID)
	}
	response.WriteJSON(w, response.R{
		Code: 0,
		Msg:  msg,
		Data: batchOperationResult{SuccessCount: s, FailCount: f, Failures: failures},
		TS:   time.Now().UnixMilli(),
	})
}

// inboundBatchToggle enables or disables several inbounds, then pushes each
// affected kernel's config once.

// inboundBatchToggle enables or disables several inbounds, then pushes each
// affected kernel's config once.
func (h *Handler) inboundBatchToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		IDs     []int64 `json:"ids"`
		Enabled bool    `json:"enabled"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if len(req.IDs) == 0 {
		response.WriteJSON(w, response.ErrDefault("ids不能为空"))
		return
	}
	s := 0
	f := 0
	failures := make([]batchFailureDetail, 0)
	kernelIDs := make([]int64, 0)
	seenKernel := make(map[int64]bool)
	muxNodeIDs := make(map[int64]bool)
	now := time.Now().UnixMilli()
	for _, id := range req.IDs {
		row, err := h.repo.GetNodeInbound(id)
		if err != nil || row == nil {
			f++
			failures = appendBatchFailureReason(failures, id, "", "节点服务不存在")
			continue
		}
		if (row.Enabled == 1) == req.Enabled {
			s++
			continue
		}
		row.Enabled = boolToInt(req.Enabled)
		row.UpdatedTime = now
		if err := h.repo.SaveNodeInbound(row); err != nil {
			f++
			failures = appendBatchFailure(failures, id, row.Name, err)
			continue
		}
		s++
		if !isExternalInbound(row) {
			if !seenKernel[row.KernelID] {
				seenKernel[row.KernelID] = true
				kernelIDs = append(kernelIDs, row.KernelID)
			}
			if row.MuxPort > 0 {
				muxNodeIDs[row.NodeID] = true
			}
		}
	}
	msg := "操作成功"
	for _, kernelID := range kernelIDs {
		if err := h.applyKernel(kernelID, false); err != nil {
			msg = "已保存，但下发到服务器失败: " + err.Error()
		}
	}
	for nodeID := range muxNodeIDs {
		if err := h.syncNodePortMuxIfEnabled(nodeID); err != nil {
			msg = "已保存，但更新端口复用失败: " + err.Error()
		}
	}
	response.WriteJSON(w, response.R{
		Code: 0,
		Msg:  msg,
		Data: batchOperationResult{SuccessCount: s, FailCount: f, Failures: failures},
		TS:   time.Now().UnixMilli(),
	})
}

func (h *Handler) inboundToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		ID      int64 `json:"id"`
		Enabled bool  `json:"enabled"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	row, err := h.repo.GetNodeInbound(req.ID)
	if err != nil || row == nil {
		response.WriteJSON(w, response.ErrDefault("节点服务不存在"))
		return
	}
	row.Enabled = boolToInt(req.Enabled)
	row.UpdatedTime = time.Now().UnixMilli()
	if err := h.repo.SaveNodeInbound(row); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if isExternalInbound(row) {
		response.WriteJSON(w, response.OKEmpty())
		return
	}
	if err := h.applyKernel(row.KernelID, false); err != nil {
		response.WriteJSON(w, response.R{Code: 0, Msg: "已保存，但下发到服务器失败: " + err.Error(), TS: row.UpdatedTime})
		return
	}
	if row.MuxPort > 0 {
		if err := h.syncNodePortMuxIfEnabled(row.NodeID); err != nil {
			response.WriteJSON(w, response.R{Code: 0, Msg: "已保存，但更新端口复用失败: " + err.Error(), TS: row.UpdatedTime})
			return
		}
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) inboundResetTraffic(w http.ResponseWriter, r *http.Request) {
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	if err := h.repo.ResetNodeInboundTraffic(id, time.Now().UnixMilli()); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) inboundRegenerate(w http.ResponseWriter, r *http.Request) {
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	row, err := h.repo.GetNodeInbound(id)
	if err != nil || row == nil {
		response.WriteJSON(w, response.ErrDefault("节点服务不存在"))
		return
	}
	if isExternalInbound(row) {
		response.WriteJSON(w, response.ErrDefault("导入的节点由原服务器管理，不能在面板里更换密钥"))
		return
	}
	k, err := h.repo.GetNodeKernel(row.KernelID)
	if err != nil || k == nil {
		response.WriteJSON(w, response.ErrDefault("内核不存在"))
		return
	}
	in, err := inboundFromModel(*row)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := kernel.Regenerate(k.KernelType, &in); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := applyInboundToModel(in, row); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	row.UpdatedTime = time.Now().UnixMilli()
	if err := h.repo.SaveNodeInbound(row); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.applyKernel(k.ID, false); err != nil {
		response.WriteJSON(w, response.R{Code: 0, Msg: "已重新生成，但下发到服务器失败: " + err.Error(), TS: row.UpdatedTime})
		return
	}
	if warnings := h.applyChainReferrers(row.ID); len(warnings) > 0 {
		response.WriteJSON(w, response.R{Code: 0, Msg: "已重新生成，但" + strings.Join(warnings, "；"), TS: row.UpdatedTime})
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

// ---- dispatch ----
