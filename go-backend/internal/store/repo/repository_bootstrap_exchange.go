package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go-backend/internal/store/model"
	"gorm.io/gorm"
)

// CROSS-003 方案 A:注册窗口幂等重放。
// 首次 bootstrap 换密后,保留 token 与新旧 secret 的交换记录
// (vite_config,无表结构变更):
//   - 窗口内(5 分钟)同 token 重放 → 返回同一 newSecret,不再轮换;
//   - 窗口内旧 secret 仍可认证(agent 可能只持久化了旧 secret);
//   - 窗口过期后 token 视为已消费(403),旧 secret 同步失效。

var bootstrapExchangeWindow = 5 * time.Minute // 测试可缩短窗口

type bootstrapExchange struct {
	Token     string `json:"token"`
	OldSecret string `json:"oldSecret"`
	NewSecret string `json:"newSecret"`
	ExpiresAt int64  `json:"expiresAtMs"`
}

func bootstrapExchangeKey(nodeID int64) string {
	return fmt.Sprintf("bootstrap_exchange_%d", nodeID)
}

// bootstrapPreviousKey 是旧 secret → 节点 的反向索引(sm3 前 16 hex 作键)。
func bootstrapPreviousKey(oldSecret string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(oldSecret)))
	return "bootstrap_prev_" + hex.EncodeToString(sum[:8])
}

func (r *Repository) getBootstrapExchange(nodeID int64) (*bootstrapExchange, error) {
	cfg, err := r.GetConfigByName(bootstrapExchangeKey(nodeID))
	if err != nil || cfg == nil || strings.TrimSpace(cfg.Value) == "" {
		return nil, err
	}
	var ex bootstrapExchange
	if err := json.Unmarshal([]byte(cfg.Value), &ex); err != nil {
		return nil, err
	}
	return &ex, nil
}

// RedeemNodeBootstrapToken performs the one-time secret exchange and records
// the replay window. Caller (ws server) drives the policy:
//   - ex != nil && token 匹配且未过期 → 返回 ex.NewSecret(幂等);
//   - ex != nil && 已过期或 token 不匹配 → 返回 ErrBootstrapTokenConsumed;
//   - ex == nil → 首次兑换:轮换 secret,保留 bootstrap_token 供窗口幂等。
func (r *Repository) RedeemNodeBootstrapToken(node *model.Node, token, newSecret string) (exchanged *bootstrapExchange, err error) {
	if r == nil || r.db == nil || node == nil {
		return nil, errors.New("repository not initialized")
	}
	now := time.Now().UnixMilli()
	ex, err := r.getBootstrapExchange(node.ID)
	if err != nil {
		return nil, err
	}
	if ex != nil {
		if ex.Token == strings.TrimSpace(token) && now < ex.ExpiresAt {
			return ex, nil // 窗口内幂等重放
		}
		return nil, errors.New("bootstrap token 已消费")
	}
	// 首次兑换:记录交换窗口(旧 secret 反查索引一并写入)。
	ex = &bootstrapExchange{
		Token:     strings.TrimSpace(token),
		OldSecret: node.Secret,
		NewSecret: newSecret,
		ExpiresAt: now + bootstrapExchangeWindow.Milliseconds(),
	}
	if err := r.db.Model(&model.Node{}).Where("id = ?", node.ID).Update("secret", newSecret).Error; err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(ex)
	if err := r.UpsertConfig(bootstrapExchangeKey(node.ID), string(raw), now); err != nil {
		return nil, err
	}
	prev, _ := json.Marshal(map[string]interface{}{"nodeId": node.ID, "expiresAtMs": ex.ExpiresAt})
	if err := r.UpsertConfig(bootstrapPreviousKey(ex.OldSecret), string(prev), now); err != nil {
		return nil, err
	}
	return ex, nil
}

// GetNodeByPreviousSecret resolves a node by its pre-rotation secret during
// the replay window (CROSS-003 双 secret 校验)。
func (r *Repository) GetNodeByPreviousSecret(oldSecret string) (*model.Node, error) {
	if r == nil || r.db == nil || strings.TrimSpace(oldSecret) == "" {
		return nil, nil
	}
	cfg, err := r.GetConfigByName(bootstrapPreviousKey(oldSecret))
	if err != nil || cfg == nil || strings.TrimSpace(cfg.Value) == "" {
		return nil, nil
	}
	var idx struct {
		NodeID      int64 `json:"nodeId"`
		ExpiresAtMs int64 `json:"expiresAtMs"`
	}
	if err := json.Unmarshal([]byte(cfg.Value), &idx); err != nil || idx.NodeID <= 0 {
		return nil, nil
	}
	if time.Now().UnixMilli() >= idx.ExpiresAtMs {
		return nil, nil
	}
	var n model.Node
	err = r.db.Where("id = ?", idx.NodeID).First(&n).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &n, err
}
