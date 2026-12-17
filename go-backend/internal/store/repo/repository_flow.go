package repo

import (
	"errors"
	"fmt"
	"go-backend/internal/store/model"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

type FlowUploadForwardMeta struct {
	ForwardID    int64
	UserID       int64
	UserTunnelID int64
	TunnelID     int64
	TrafficRatio float64
	TunnelFlow   int64
}

const flowUploadForwardMetaChunkSize = 500

func chunkFlowUploadForwardIDs(ids []int64) [][]int64 {
	if len(ids) == 0 {
		return nil
	}
	chunks := make([][]int64, 0, (len(ids)+flowUploadForwardMetaChunkSize-1)/flowUploadForwardMetaChunkSize)
	for start := 0; start < len(ids); start += flowUploadForwardMetaChunkSize {
		end := start + flowUploadForwardMetaChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunks = append(chunks, ids[start:end])
	}
	return chunks
}

func (r *Repository) GetFlowUploadForwardMetas(forwardIDs []int64) (map[int64]FlowUploadForwardMeta, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	if len(forwardIDs) == 0 {
		return map[int64]FlowUploadForwardMeta{}, nil
	}

	ids := make([]int64, 0, len(forwardIDs))
	seen := make(map[int64]struct{}, len(forwardIDs))
	for _, id := range forwardIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return map[int64]FlowUploadForwardMeta{}, nil
	}

	type row struct {
		ForwardID    int64   `gorm:"column:forward_id"`
		UserID       int64   `gorm:"column:user_id"`
		UserTunnelID int64   `gorm:"column:user_tunnel_id"`
		TunnelID     int64   `gorm:"column:tunnel_id"`
		TrafficRatio float64 `gorm:"column:traffic_ratio"`
		TunnelFlow   int64   `gorm:"column:tunnel_flow"`
	}

	out := make(map[int64]FlowUploadForwardMeta, len(ids))
	for _, chunk := range chunkFlowUploadForwardIDs(ids) {
		var rows []row
		err := r.db.Table("forward AS f").
			Select("f.id AS forward_id, f.user_id AS user_id, COALESCE(ut.id, 0) AS user_tunnel_id, f.tunnel_id AS tunnel_id, COALESCE(t.traffic_ratio, 1) AS traffic_ratio, COALESCE(t.flow, 1) AS tunnel_flow").
			Joins("LEFT JOIN tunnel t ON t.id = f.tunnel_id").
			Joins("LEFT JOIN user_tunnel ut ON ut.user_id = f.user_id AND ut.tunnel_id = f.tunnel_id").
			Where("f.id IN ?", chunk).
			Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ForwardID] = FlowUploadForwardMeta{
				ForwardID:    row.ForwardID,
				UserID:       row.UserID,
				UserTunnelID: row.UserTunnelID,
				TunnelID:     row.TunnelID,
				TrafficRatio: row.TrafficRatio,
				TunnelFlow:   row.TunnelFlow,
			}
		}
	}
	return out, nil
}

func (r *Repository) UpdateForwardStatus(forwardID int64, status int, now int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	return r.db.Model(&model.Forward{}).Where("id = ?", forwardID).Updates(map[string]interface{}{
		"status": status, "updated_time": now,
	}).Error
}

func (r *Repository) ListActiveForwardsByUserTunnel(userID, tunnelID int64) ([]model.ForwardRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var forwards []model.Forward
	err := r.db.Where("user_id = ? AND tunnel_id = ? AND status = 1", userID, tunnelID).Order("id ASC").Find(&forwards).Error
	if err != nil {
		return nil, err
	}
	rows := make([]model.ForwardRecord, 0, len(forwards))
	for _, f := range forwards {
		proxyProtocolReceive, proxyProtocolSend := normalizeForwardProxyProtocol(f.ProxyProtocol, f.ProxyProtocolReceive, f.ProxyProtocolSend)
		rows = append(rows, model.ForwardRecord{
			ID:                   f.ID,
			UserID:               f.UserID,
			UserName:             f.UserName,
			Name:                 f.Name,
			TunnelID:             f.TunnelID,
			RemoteAddr:           f.RemoteAddr,
			Strategy:             f.Strategy,
			Status:               f.Status,
			SpeedID:              f.SpeedID,
			MaxConn:              f.MaxConn,
			IPMaxConn:            f.IPMaxConn,
			IPSpeedID:            f.IPSpeedID,
			ProxyProtocol:        f.ProxyProtocol,
			ProxyProtocolReceive: proxyProtocolReceive,
			ProxyProtocolSend:    proxyProtocolSend,
		})
	}
	for i := range rows {
		if strings.TrimSpace(rows[i].Strategy) == "" {
			rows[i].Strategy = "fifo"
		}
	}
	return rows, nil
}

func (r *Repository) GetForwardRecord(forwardID int64) (*model.ForwardRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var f model.Forward
	err := r.db.Where("id = ?", forwardID).First(&f).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	proxyProtocolReceive, proxyProtocolSend := normalizeForwardProxyProtocol(f.ProxyProtocol, f.ProxyProtocolReceive, f.ProxyProtocolSend)
	fr := model.ForwardRecord{
		ID:                   f.ID,
		UserID:               f.UserID,
		UserName:             f.UserName,
		Name:                 f.Name,
		TunnelID:             f.TunnelID,
		RemoteAddr:           f.RemoteAddr,
		Strategy:             f.Strategy,
		Status:               f.Status,
		SpeedID:              f.SpeedID,
		MaxConn:              f.MaxConn,
		IPMaxConn:            f.IPMaxConn,
		IPSpeedID:            f.IPSpeedID,
		ProxyProtocol:        f.ProxyProtocol,
		ProxyProtocolReceive: proxyProtocolReceive,
		ProxyProtocolSend:    proxyProtocolSend,
	}
	if strings.TrimSpace(fr.Strategy) == "" {
		fr.Strategy = "fifo"
	}
	return &fr, nil
}

func (r *Repository) GetTunnelRecord(tunnelID int64) (*model.TunnelRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var t model.Tunnel
	err := r.db.Where("id = ?", tunnelID).First(&t).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	tr := model.TunnelRecord{
		ID:              t.ID,
		Secret:          t.Secret,
		Type:            t.Type,
		Status:          t.Status,
		Flow:            t.Flow,
		TrafficRatio:    t.TrafficRatio,
		Protocol:        t.Protocol,
		ProbeTargetHost: t.ProbeTargetHost,
		Transport:       t.Transport,
		PoolCfg:         t.PoolCfg,
		ProbeTargetPort: t.ProbeTargetPort,
	}
	if tr.Flow <= 0 {
		tr.Flow = 1
	}
	if tr.TrafficRatio <= 0 {
		tr.TrafficRatio = 1
	}
	return &tr, nil
}

func (r *Repository) TunnelExists(tunnelID int64) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("repository not initialized")
	}
	var count int64
	err := r.db.Model(&model.Tunnel{}).Where("id = ?", tunnelID).Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *Repository) ForwardExists(forwardID int64) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("repository not initialized")
	}
	var count int64
	err := r.db.Model(&model.Forward{}).Where("id = ?", forwardID).Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func sortedFlowUploadTargetIDs(totals map[int64][2]int64) []int64 {
	ids := make([]int64, 0, len(totals))
	for id := range totals {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (r *Repository) ApplyFlowUploadDeltasBatchAt(deltas []FlowUploadCounterDelta, now time.Time) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	if len(deltas) == 0 {
		return nil
	}

	return r.db.Transaction(func(tx *gorm.DB) error {
		return applyFlowUploadDeltasTx(tx, deltas, now)
	})
}

func applyFlowUploadDeltasTx(tx *gorm.DB, deltas []FlowUploadCounterDelta, now time.Time) error {
	if tx == nil {
		return errors.New("database unavailable")
	}
	if len(deltas) == 0 {
		return nil
	}

	forwardTotals := make(map[int64][2]int64, len(deltas))
	userTotals := make(map[int64][2]int64, len(deltas))
	userTunnelTotals := make(map[int64][2]int64, len(deltas))
	for _, delta := range deltas {
		if delta.ForwardID > 0 {
			current := forwardTotals[delta.ForwardID]
			current[0] += delta.InFlow
			current[1] += delta.OutFlow
			forwardTotals[delta.ForwardID] = current
		}
		if delta.UserID > 0 {
			current := userTotals[delta.UserID]
			current[0] += delta.InFlow
			current[1] += delta.OutFlow
			userTotals[delta.UserID] = current
		}
		if delta.UserTunnelID > 0 {
			current := userTunnelTotals[delta.UserTunnelID]
			current[0] += delta.InFlow
			current[1] += delta.OutFlow
			userTunnelTotals[delta.UserTunnelID] = current
		}
	}

	// Roll the cycle before adding a new upload, including when the scheduled
	// job was missed. The row locks and increments share this transaction.
	if _, err := rollMonthlyFlowTx(tx, "user", sortedFlowUploadTargetIDs(userTotals), now); err != nil {
		return err
	}
	if _, err := rollMonthlyFlowTx(tx, "user_tunnel", sortedFlowUploadTargetIDs(userTunnelTotals), now); err != nil {
		return err
	}

	// 修复(ELYRA-035):原实现每目标一行 UPDATE(语句数线性于节点服务数),
	// 现按表聚合为 CASE 批量更新(每表一条语句,按 300 目标分块适配
	// SQLite 参数上限)。
	if err := applyFlowDeltaUpdatesTx(tx, "forward", "id", forwardTotals); err != nil {
		return err
	}
	if err := applyFlowDeltaUpdatesTx(tx, "user", "id", userTotals); err != nil {
		return err
	}
	if err := applyFlowDeltaUpdatesTx(tx, "user_tunnel", "id", userTunnelTotals); err != nil {
		return err
	}
	return nil
}

// applyFlowDeltaUpdatesTx applies counter deltas with one UPDATE per chunk:
// in_flow += CASE id ... END, out_flow += CASE id ... END, WHERE id IN (...).
const flowDeltaChunk = 300

func applyFlowDeltaUpdatesTx(tx *gorm.DB, table, idCol string, totals map[int64][2]int64) error {
	ids := sortedFlowUploadTargetIDs(totals)
	for start := 0; start < len(ids); start += flowDeltaChunk {
		end := start + flowDeltaChunk
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		var inCase, outCase strings.Builder
		args := make([]interface{}, 0, len(chunk)*4+len(chunk))
		for _, id := range chunk {
			total := totals[id]
			inCase.WriteString("WHEN ? THEN ? ")
			outCase.WriteString("WHEN ? THEN ? ")
			args = append(args, id, total[0], id, total[1])
		}
		// inCase/outCase 依次绑定:两段 args 顺序追加,SQL 顺序一致。
		for _, id := range chunk {
			args = append(args, id)
		}
		sql := fmt.Sprintf(
			// 修复(生产报障):表名加双引号——PostgreSQL 保留字 "user"
			// 未引号时报 "syntax error at or near user"(SQLite 宽容,
			// PG 上整批 503,流量与遥测全部丢失)。
			"UPDATE \"%s\" SET in_flow = in_flow + (CASE %s %s ELSE 0 END), out_flow = out_flow + (CASE %s %s ELSE 0 END) WHERE %s IN (%s)",
			table, idCol, inCase.String(), idCol, outCase.String(), idCol, placeholders(len(chunk)))
		if err := tx.Exec(sql, args...).Error; err != nil {
			return err
		}
	}
	return nil
}

func placeholders(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("?")
	}
	return b.String()
}
