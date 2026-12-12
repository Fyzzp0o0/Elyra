package handler

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

var (
	reachProbeInterval = 3 * time.Minute
	// 慢节点(跨境 socks5 实测建连 1.8-4s)在 4s 超时下被误判
	// 连不上;放宽到 8s,慢但可用的节点不再误报。
	reachProbeTimeout = 8 * time.Second
)

const reachProbeParallel = 16

// reachProbe is the last TCP reachability check of an inbound (one the panel
// built or an imported node), made from the panel server. Inbounds the panel
// cannot meaningfully dial are skipped: UDP-only protocols (Hysteria2,
// TUIC), loopback listeners, relay-whitelisted ports, and built inbounds
// whose node is offline or whose kernel is not running (those already show,
// and alert, as such).
type reachProbe struct {
	OK        bool   `json:"ok"`
	Skipped   bool   `json:"skipped,omitempty"`
	LatencyMs int64  `json:"latencyMs,omitempty"`
	Error     string `json:"error,omitempty"`
	Warning   string `json:"warning,omitempty"`
	CheckedAt int64  `json:"checkedAt"`
	// From is where the check ran when not from the panel server.
	From string `json:"from,omitempty"`
	// Points is a node's latency to each reference point (node_latency.go).
	Points []latencyPoint `json:"points,omitempty"`
}

// probeRounds remembers when the round that stored each result started
// (unix ns). Rounds overlap (scheduled, clicked, after a reconnect), and a
// slow round that started earlier must not overwrite a newer result with
// what it saw before, such as a node that was still offline.
type probeRounds map[int64]int64

// take reports whether a round that started at started may store id's
// result, and records it as the latest when so.
func (r probeRounds) take(id, started int64) bool {
	if r[id] > started {
		return false
	}
	r[id] = started
	return true
}

type reachProbeStore struct {
	mu      sync.RWMutex
	results map[int64]reachProbe
	rounds  probeRounds
	// failStreak counts consecutive failed probes; down marks nodes already
	// reported as unreachable, so alerts fire once per outage.
	failStreak map[int64]int
	down       map[int64]bool
}

func newReachProbeStore() *reachProbeStore {
	return &reachProbeStore{
		results:    make(map[int64]reachProbe),
		rounds:     make(probeRounds),
		failStreak: make(map[int64]int),
		down:       make(map[int64]bool),
	}
}

type probeTransition struct {
	row  model.NodeInbound
	down bool
	err  string
}

// track updates the outage state of enabled nodes and returns the ones that
// just went down (after notifyInboundDownStreak failures) or came back.
func (s *reachProbeStore) track(rows map[int64]model.NodeInbound, results map[int64]reachProbe) []probeTransition {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []probeTransition
	for id, p := range results {
		row, ok := rows[id]
		if !ok || p.Skipped || row.Enabled != 1 {
			delete(s.failStreak, id)
			delete(s.down, id)
			continue
		}
		if p.OK {
			delete(s.failStreak, id)
			if s.down[id] {
				delete(s.down, id)
				out = append(out, probeTransition{row: row})
			}
			continue
		}
		s.failStreak[id]++
		if s.failStreak[id] >= notifyInboundDownStreak && !s.down[id] {
			s.down[id] = true
			out = append(out, probeTransition{row: row, down: true, err: p.Error})
		}
	}
	return out
}

func (s *reachProbeStore) get(id int64) (reachProbe, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.results[id]
	return p, ok
}

// replaceRound is replace for a round that started at started (unix ns):
// results of a newer round that already finished are kept.
func (s *reachProbeStore) replaceRound(results map[int64]reachProbe, all bool, started int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if all {
		for id := range s.results {
			if _, ok := results[id]; !ok && s.rounds.take(id, started) {
				delete(s.results, id)
				delete(s.rounds, id)
			}
		}
		for id := range s.failStreak {
			if _, ok := results[id]; !ok {
				delete(s.failStreak, id)
			}
		}
		for id := range s.down {
			if _, ok := results[id]; !ok {
				delete(s.down, id)
			}
		}
	}
	for id, p := range results {
		if s.rounds.take(id, started) {
			s.results[id] = p
		}
	}
}

// reachProbeHost returns the address clients use to reach the inbound, or ""
// when the panel should not probe it. Built inbounds are dialed at their
// share host, else their node's server IP (as chainEndpoint does); the panel
// is not on a relay whitelist, so whitelisted ports would always look down.
// builtNode reports a built inbound's node server IP and whether its node is
// online with the kernel running.
func reachProbeHost(row *model.NodeInbound, builtNode func(row *model.NodeInbound) (ip string, live bool)) string {
	if row.Protocol == kernel.ProtocolHysteria2 || row.Protocol == kernel.ProtocolTUIC || row.Protocol == kernel.ProtocolWireGuard {
		return ""
	}
	if row.Protocol == kernel.ProtocolMieru {
		if isExternalInbound(row) {
			if p := importedProxy(row); p != nil {
				if tr, _ := p["transport"].(string); strings.EqualFold(strings.TrimSpace(tr), "UDP") {
					return ""
				}
			}
		} else if in, err := inboundFromModel(*row); err == nil && in.Transport.Type == kernel.TransportUDP {
			return ""
		}
	}
	if isExternalInbound(row) {
		return row.Listen // imports store the node's address here
	}
	if row.RelayWhitelist == 1 || (isLoopbackListen(row.Listen) && row.SharePort == 0) {
		return ""
	}
	ip, live := builtNode(row)
	if !live {
		return ""
	}
	return firstNonEmpty(strings.TrimSpace(row.ShareHost), ip)
}

// reachDial dials an inbound from the panel server; tests replace it.
var reachDial = func(ctx context.Context, addr string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: reachProbeTimeout}
	return dialer.DialContext(ctx, "tcp", addr)
}

// errPanelNoRoute: the panel server has no route to the address at all,
// typically an IPv6-only node while the panel server has no IPv6.
// That says nothing about the node, so it is not reported down.
var errPanelNoRoute = errors.New("面板服务器没有到该地址的网络（通常是面板没有 IPv6）")

// panelNoRoute: no route to the network (panel host without IPv6),
// no usable source address, or IPv6 switched off on the panel host.
func panelNoRoute(err error) bool {
	return errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EADDRNOTAVAIL) ||
		errors.Is(err, syscall.EAFNOSUPPORT)
}

func probeInboundAt(ctx context.Context, row *model.NodeInbound, host string, port int) (reachProbe, error) {
	now := time.Now()
	if host == "" {
		return reachProbe{Skipped: true, CheckedAt: now.UnixMilli()}, nil
	}
	conn, err := reachDial(ctx, net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		if panelNoRoute(err) {
			return reachProbe{Skipped: true, Error: errPanelNoRoute.Error(), CheckedAt: time.Now().UnixMilli()}, errPanelNoRoute
		}
		return reachProbe{Error: probeErrorText(err), CheckedAt: time.Now().UnixMilli()}, nil
	}
	defer conn.Close()
	// 外部 socks5 入站:TCP 通不代表可用,继续验证 SOCKS5 握手
	// (方法协商 + 用户名密码认证 + CONNECT 1.1.1.1:443),避免
	// 凭据错误或服务异常的节点被误判为可用。
	if row != nil && isExternalInbound(row) && strings.EqualFold(row.Protocol, "socks5") {
		u, pw := "", ""
		if p := importedProxy(row); p != nil {
			str := func(k string) string {
				if v, ok := p[k]; ok {
					if s, ok := v.(string); ok {
						return strings.TrimSpace(s)
					}
				}
				return ""
			}
			u, pw = str("username"), str("password")
		}
		if warn, err := socks5Verify(ctx, conn, u, pw); err != nil {
			return reachProbe{Error: probeErrorText(err), CheckedAt: time.Now().UnixMilli()}, nil
		} else if warn != "" {
			latency := time.Since(now).Milliseconds()
			if latency < 1 {
				latency = 1
			}
			return reachProbe{OK: true, LatencyMs: latency, Warning: warn, CheckedAt: time.Now().UnixMilli()}, nil
		}
	}
	latency := time.Since(now).Milliseconds()
	if latency < 1 {
		latency = 1
	}
	return reachProbe{OK: true, LatencyMs: latency, CheckedAt: time.Now().UnixMilli()}, nil
}

// socks5Verify performs a full SOCKS5 handshake (RFC 1928) plus a CONNECT
// to 1.1.1.1:443, verifying method negotiation, optional username/password
// authentication and the node's egress capability.
// socks5VerifyTarget 与 socks5VerifyTLSConfig 可被测试替换。
var (
	socks5VerifyTarget    = "1.1.1.1:443"
	socks5VerifyTLSConfig = &tls.Config{ServerName: "1.1.1.1", MinVersion: tls.VersionTLS12}
)

// socks5Verify 校验握手与凭据,并在 CONNECT 之后通过隧道发一个
// 真实 HTTPS 请求验证数据通路(与 IP 质量探测脚本同原理:数据
// 真的能往返才算测活)。CONNECT 被拒 / TLS / HTTP 失败降级为
// 警告返回(很多节点限制出站目标,不能因此判定不可用)。
func socks5Verify(ctx context.Context, conn net.Conn, username, password string) (string, error) {
	const stepTimeout = 6 * time.Second
	step := func(fn func() error) error {
		done := make(chan error, 1)
		go func() { done <- fn() }()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(stepTimeout):
			return errors.New("socks5 握手超时")
		}
	}
	readFull := func(buf []byte) error {
		_, err := io.ReadFull(conn, buf)
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(stepTimeout + 2*time.Second))
	defer conn.SetDeadline(time.Time{})

	// 方法协商:no-auth + 用户名密码
	if err := step(func() error {
		_, err := conn.Write([]byte{0x05, 0x02, 0x00, 0x02})
		return err
	}); err != nil {
		return "", fmt.Errorf("socks5 无法写入协商请求: %w", err)
	}
	var reply [2]byte
	if err := step(func() error { return readFull(reply[:]) }); err != nil {
		return "", fmt.Errorf("socks5 协商无响应: %w", err)
	}
	if reply[0] != 0x05 {
		return "", errors.New("socks5 协议版本不符")
	}
	switch reply[1] {
	case 0x00: // 无认证
	case 0x02: // 用户名密码
		if err := step(func() error {
			if len(username) > 255 || len(password) > 255 {
				return errors.New("socks5 凭据过长")
			}
			buf := []byte{0x01, byte(len(username))}
			buf = append(buf, username...)
			buf = append(buf, byte(len(password)))
			buf = append(buf, password...)
			_, err := conn.Write(buf)
			return err
		}); err != nil {
			return "", fmt.Errorf("socks5 无法发送凭据: %w", err)
		}
		var authReply [2]byte
		if err := step(func() error { return readFull(authReply[:]) }); err != nil {
			return "", fmt.Errorf("socks5 认证无响应: %w", err)
		}
		if authReply[1] != 0x00 {
			return "", errors.New("socks5 用户名或密码错误")
		}
	default:
		return "", errors.New("socks5 不支持可用的认证方式")
	}

	// CONNECT 到验证目标
	if err := step(func() error {
		_, err := conn.Write([]byte{0x05, 0x01, 0x00, 0x01, 1, 1, 1, 1, 0x01, 0xBB})
		return err
	}); err != nil {
		return "", fmt.Errorf("socks5 无法发起连接: %w", err)
	}
	var connReply [4]byte
	if err := step(func() error { return readFull(connReply[:]) }); err != nil {
		return "", fmt.Errorf("socks5 连接无响应: %w", err)
	}
	// 应答是变长的:按 atyp 排空剩余绑定地址字节,否则残留字节
	// 会污染后续 TLS 握手。
	switch connReply[3] {
	case 0x01:
		_ = step(func() error { return readFull(make([]byte, 4+2)) })
	case 0x03:
		var lb [1]byte
		_ = step(func() error { return readFull(lb[:]) })
		_ = step(func() error { return readFull(make([]byte, int(lb[0])+2)) })
	case 0x04:
		_ = step(func() error { return readFull(make([]byte, 16+2)) })
	}
	if connReply[1] != 0x00 {
		// 出站被节点策略限制(常见):仅警告,不判不可用
		return "socks5 出站连接被拒绝(可能限制了出站目标)", nil
	}

	// 隧道内真实 HTTPS 请求:验证数据真的能往返(测活的关键一步)。
	verifyTLS := func() error {
		tlsConn := tls.Client(conn, socks5VerifyTLSConfig)
		if err := tlsConn.Handshake(); err != nil {
			return fmt.Errorf("TLS 握手失败: %w", err)
		}
		host := strings.TrimSuffix(socks5VerifyTarget, ":443")
		req := "GET / HTTP/1.1\r\nHost: " + host + "\r\nUser-Agent: elyra-probe/1\r\nConnection: close\r\n\r\n"
		if _, err := tlsConn.Write([]byte(req)); err != nil {
			return fmt.Errorf("写入请求失败: %w", err)
		}
		head := make([]byte, 12)
		if _, err := io.ReadFull(tlsConn, head); err != nil {
			return fmt.Errorf("读取响应失败: %w", err)
		}
		if !bytes.HasPrefix(head, []byte("HTTP/1.")) {
			return errors.New("响应不是 HTTP")
		}
		_ = tlsConn.Close()
		return nil
	}
	if err := step(verifyTLS); err != nil {
		// 数据通路不通(可能 MITM 或目标过滤):仅警告,不判不可用
		return fmt.Sprintf("socks5 出站数据通路异常(%v)", err), nil
	}
	return "", nil
}

// probeInboundFromNode is the fallback when the panel cannot route to a
// built inbound: its own node dials the address. That confirms the kernel
// listens there, not that outside clients get through a firewall.
func (h *Handler) probeInboundFromNode(nodeID int64, host string, port int) reachProbe {
	const from = "服务器自检（面板没有 IPv6）"
	data, err := nodeLatencyPing(h, nodeID, host, port)
	now := time.Now().UnixMilli()
	if err != nil {
		return reachProbe{Skipped: true, Error: errPanelNoRoute.Error(), From: from, CheckedAt: now}
	}
	if !asBool(data["success"], false) {
		return reachProbe{Error: "无法连接", From: from, CheckedAt: now}
	}
	latency := int64(asFloat(data["averageTime"], 0) + 0.5)
	if latency < 1 {
		latency = 1
	}
	return reachProbe{OK: true, LatencyMs: latency, From: from, CheckedAt: now}
}

func probeErrorText(err error) string {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "域名解析失败"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "连接超时"
	}
	return "无法连接"
}

// probeInboundReach checks the given inbounds (all of them when ids is
// empty) in parallel and records the results.
func (h *Handler) probeInboundReach(ctx context.Context, ids []int64) (map[int64]reachProbe, error) {
	started := time.Now().UnixNano()
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		return nil, err
	}
	want := make(map[int64]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	targets := make([]model.NodeInbound, 0)
	for _, row := range rows {
		if len(ids) > 0 && !want[row.ID] {
			continue
		}
		targets = append(targets, row)
	}
	nodes := make(map[int64]*model.Node)
	kernelRunning := make(map[int64]bool)
	builtNode := func(row *model.NodeInbound) (string, bool) {
		node, ok := nodes[row.NodeID]
		if !ok {
			node, _ = h.repo.GetNodeByID(row.NodeID)
			nodes[row.NodeID] = node
		}
		running, ok := kernelRunning[row.KernelID]
		if !ok {
			k, _ := h.repo.GetNodeKernel(row.KernelID)
			running = k != nil && k.Status == kernelStatusRunning
			kernelRunning[row.KernelID] = running
		}
		if node == nil || node.Status != 1 || !running {
			return "", false
		}
		return inboundShareAddress(row, node), true
	}
	hosts := make(map[int64]string, len(targets))
	for _, row := range targets {
		hosts[row.ID] = reachProbeHost(&row, builtNode)
	}

	results := make(map[int64]reachProbe, len(targets))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, reachProbeParallel)
	for _, row := range targets {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(row model.NodeInbound) {
			defer wg.Done()
			defer func() { <-sem }()
			probePort := effectiveSharePort(&row)
			p, err := probeInboundAt(ctx, &row, hosts[row.ID], probePort)
			if errors.Is(err, errPanelNoRoute) && !isExternalInbound(&row) {
				p = h.probeInboundFromNode(row.NodeID, hosts[row.ID], probePort)
			}
			// 外部节点常因供应商限流/接受队列瞬时拒绝:失败再试一次,
			// 避免慢节点(实测建连 1.8-4s)被单次瞬时失败误判。
			if isExternalInbound(&row) && err == nil && !p.OK && !p.Skipped && ctx.Err() == nil {
				time.Sleep(1500 * time.Millisecond)
				if p2, err2 := probeInboundAt(ctx, &row, hosts[row.ID], probePort); err2 == nil {
					p = p2
				}
			}
			mu.Lock()
			results[row.ID] = p
			mu.Unlock()
		}(row)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	h.reachProbes.replaceRound(results, len(ids) == 0, started)
	// Outage streaks count scheduled rounds only: a click or a reconnect
	// check (which can run before the kernel is back) is not one.
	if len(ids) > 0 {
		return results, nil
	}

	byID := make(map[int64]model.NodeInbound, len(targets))
	for _, row := range targets {
		byID[row.ID] = row
	}
	for _, t := range h.reachProbes.track(byID, results) {
		addr := net.JoinHostPort(hosts[t.row.ID], strconv.Itoa(effectiveSharePort(&t.row)))
		key := strconv.FormatInt(t.row.ID, 10)
		if t.down {
			from := firstNonEmpty(results[t.row.ID].From, "面板服务器")
			h.notifyIncident(t.row.NodeID, notifyEventInboundDown, []string{key}, "节点连不上",
				fmt.Sprintf("节点：%s\n地址：%s\n原因：%s（从%s检测）", t.row.Name, addr, t.err, from))
		} else if h.incidentAlerted(notifyEventInboundDown, key) {
			h.notifyForNode(t.row.NodeID, notifyEventInboundDown, "节点已恢复",
				fmt.Sprintf("节点：%s\n地址：%s", t.row.Name, addr))
		}
	}
	return results, nil
}

func (h *Handler) runReachProbeLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(reachProbeInterval)
	defer ticker.Stop()
	for {
		if _, err := h.probeInboundReach(ctx, nil); err != nil && ctx.Err() == nil {
			log.Printf("inbound reachability probe failed: %v", err)
		}
		if _, err := h.probeNodeLatency(ctx, nil); err != nil && ctx.Err() == nil {
			log.Printf("node latency probe failed: %v", err)
		}
		if _, err := h.probeRelayLatency(ctx, nil); err != nil && ctx.Err() == nil {
			log.Printf("relay latency probe failed: %v", err)
		}
		if _, err := h.traceNodeRoutes(ctx, nil, false); err != nil && ctx.Err() == nil {
			log.Printf("node route trace failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// inboundProbe checks inbounds now: the given ids, or all of them.
func (h *Handler) inboundProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	results, err := h.probeInboundReach(r.Context(), req.IDs)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	// Built inbounds show their node's latency, so measure those nodes too.
	var nodeIDs []int64
	seen := make(map[int64]bool)
	for _, row := range rows {
		if _, ok := results[row.ID]; ok && !isExternalInbound(&row) && !seen[row.NodeID] {
			seen[row.NodeID] = true
			nodeIDs = append(nodeIDs, row.NodeID)
		}
	}
	if len(nodeIDs) > 0 && len(h.latencyPool()) > 0 {
		if len(req.IDs) == 0 {
			nodeIDs = nil
		}
		if _, err := h.probeNodeLatency(r.Context(), nodeIDs); err != nil {
			log.Printf("node latency probe failed: %v", err)
		}
	}
	out := make(map[string]reachProbe, len(results))
	for _, row := range rows {
		if _, ok := results[row.ID]; !ok {
			continue
		}
		if v := h.inboundProbeView(&row); v != nil {
			out[strconv.FormatInt(row.ID, 10)] = *v
		}
	}
	response.WriteJSON(w, response.OK(out))
}
