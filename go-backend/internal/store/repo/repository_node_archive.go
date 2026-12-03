package repo

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"go-backend/internal/store/model"
)

// NodeArchiveSnapshot is the JSON payload stored in NodeArchive.Snapshot.
// All rows that reference the node are captured so a restore can rebuild the
// exact configuration on the same or a different machine.
type NodeArchiveSnapshot struct {
	Node               model.Node                      `json:"node"`
	ChainTunnels       []model.ChainTunnel             `json:"chainTunnels"`
	ForwardPorts       []model.ForwardPort             `json:"forwardPorts"`
	FederationBindings []model.FederationTunnelBinding `json:"federationBindings"`
	Kernels            []model.NodeKernel              `json:"kernels"`
	// Inbound archives (kind=inbound) carry the inbound and its references.
	Inbound         *model.NodeInbound         `json:"inbound,omitempty"`
	InboundCounters []model.NodeInboundCounter `json:"inboundCounters,omitempty"`
	InboundRelays   []model.NodeInboundRelay   `json:"inboundRelays,omitempty"`
	// TunnelNames maps tunnel ids to names, for restore reports and the UI.
	TunnelNames map[int64]string `json:"tunnelNames"`
}

// ArchiveNodeCascade snapshots a node and its references into node_archive,
// then deletes them. Traffic history (node_traffic) is kept so a restore can
// continue the same counters.
func (r *Repository) ArchiveNodeCascade(nodeID int64, reason string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("repository not initialized")
	}
	var archiveID int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var node model.Node
		if err := tx.Where("id = ?", nodeID).First(&node).Error; err != nil {
			return normalizeNotFoundErr(err)
		}

		snap := NodeArchiveSnapshot{Node: node, TunnelNames: map[int64]string{}}
		if err := tx.Where("node_id = ?", nodeID).Order("id ASC").Find(&snap.ChainTunnels).Error; err != nil {
			return err
		}
		if err := tx.Where("node_id = ?", nodeID).Order("id ASC").Find(&snap.ForwardPorts).Error; err != nil {
			return err
		}
		if err := tx.Where("node_id = ?", nodeID).Order("id ASC").Find(&snap.FederationBindings).Error; err != nil {
			return err
		}
		if err := tx.Where("node_id = ?", nodeID).Order("id ASC").Find(&snap.Kernels).Error; err != nil {
			return err
		}

		tunnelIDs := map[int64]struct{}{}
		for _, ct := range snap.ChainTunnels {
			tunnelIDs[ct.TunnelID] = struct{}{}
		}
		for _, fb := range snap.FederationBindings {
			tunnelIDs[fb.TunnelID] = struct{}{}
		}
		if len(tunnelIDs) > 0 {
			ids := make([]int64, 0, len(tunnelIDs))
			for id := range tunnelIDs {
				ids = append(ids, id)
			}
			var tunnels []model.Tunnel
			if err := tx.Select("id", "name").Where("id IN ?", ids).Find(&tunnels).Error; err != nil {
				return err
			}
			for _, t := range tunnels {
				snap.TunnelNames[t.ID] = t.Name
			}
		}

		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		archive := model.NodeArchive{
			NodeID:    nodeID,
			Name:      node.Name,
			Snapshot:  string(raw),
			DeletedAt: time.Now().UnixMilli(),
			Reason:    reason,
		}
		if err := tx.Create(&archive).Error; err != nil {
			return err
		}
		archiveID = archive.ID

		// Delete the referencing rows and the node, keeping traffic history.
		return deleteNodeReferencesTx(tx, nodeID, false)
	})
	return archiveID, err
}

// ArchiveInboundCascade snapshots a kernel inbound (full xray config in its
// Settings/Transport/Security) plus its counters and relays, then deletes it.
func (r *Repository) ArchiveInboundCascade(inboundID int64, reason string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("repository not initialized")
	}
	var archiveID int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var inb model.NodeInbound
		if err := tx.Where("id = ?", inboundID).First(&inb).Error; err != nil {
			return normalizeNotFoundErr(err)
		}
		snap := NodeArchiveSnapshot{Inbound: &inb, TunnelNames: map[int64]string{}}
		if err := tx.Where("inbound_id = ?", inboundID).Order("id ASC").Find(&snap.InboundCounters).Error; err != nil {
			return err
		}
		if err := tx.Where("inbound_id = ?", inboundID).Order("id ASC").Find(&snap.InboundRelays).Error; err != nil {
			return err
		}
		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		archive := model.NodeArchive{
			NodeID:    inb.NodeID,
			Name:      inb.Name,
			Snapshot:  string(raw),
			DeletedAt: time.Now().UnixMilli(),
			Reason:    reason,
			Kind:      "inbound",
		}
		if err := tx.Create(&archive).Error; err != nil {
			return err
		}
		archiveID = archive.ID

		if err := tx.Where("inbound_id = ?", inboundID).Delete(&model.NodeInboundCounter{}).Error; err != nil {
			return err
		}
		if err := tx.Where("inbound_id = ?", inboundID).Delete(&model.NodeInboundRelay{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", inboundID).Delete(&model.NodeInbound{}).Error
	})
	return archiveID, err
}

// RestoreInboundArchive writes an inbound snapshot back and returns the
// restored inbound id.
func (r *Repository) RestoreInboundArchive(id int64) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("repository not initialized")
	}
	var restoredID int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var a model.NodeArchive
		if err := tx.Where("id = ?", id).First(&a).Error; err != nil {
			return normalizeNotFoundErr(err)
		}
		var snap NodeArchiveSnapshot
		if err := json.Unmarshal([]byte(a.Snapshot), &snap); err != nil {
			return err
		}
		if snap.Inbound == nil {
			return errors.New("快照不含入站配置")
		}
		inb := *snap.Inbound
		inb.ID = 0
		inb.Enabled = 1
		inb.UploadBytes = 0
		inb.DownloadBytes = 0
		if err := tx.Create(&inb).Error; err != nil {
			return err
		}
		restoredID = inb.ID
		for _, c := range snap.InboundCounters {
			c.ID = 0
			c.InboundID = inb.ID
			if err := tx.Create(&c).Error; err != nil {
				return err
			}
		}
		for _, rel := range snap.InboundRelays {
			rel.ID = 0
			rel.InboundID = inb.ID
			if err := tx.Create(&rel).Error; err != nil {
				return err
			}
		}
		return tx.Where("id = ?", id).Delete(&model.NodeArchive{}).Error
	})
	return restoredID, err
}

// DeleteNodeCascadeKeepTraffic deletes a node and its references but keeps
// node_traffic, used by the archive path.
func (r *Repository) DeleteNodeCascadeKeepTraffic(nodeID int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		return deleteNodeReferencesTx(tx, nodeID, false)
	})
}

// ListNodeArchives returns archives newest first.
func (r *Repository) ListNodeArchives() ([]model.NodeArchive, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var out []model.NodeArchive
	err := r.db.Order("deleted_at DESC").Find(&out).Error
	return out, err
}

// GetNodeArchive returns one archive row.
func (r *Repository) GetNodeArchive(id int64) (*model.NodeArchive, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var a model.NodeArchive
	if err := r.db.Where("id = ?", id).First(&a).Error; err != nil {
		return nil, normalizeNotFoundErr(err)
	}
	return &a, nil
}

// RestoreNodeArchive writes the snapshot back. The original node id is reused
// when free; otherwise the node and every referencing row are remapped to a
// fresh id. The restored node comes back offline (status 0) so the agent
// registers it on reconnect.
func (r *Repository) RestoreNodeArchive(id int64) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("repository not initialized")
	}
	var restoredID int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var a model.NodeArchive
		if err := tx.Where("id = ?", id).First(&a).Error; err != nil {
			return normalizeNotFoundErr(err)
		}
		var snap NodeArchiveSnapshot
		if err := json.Unmarshal([]byte(a.Snapshot), &snap); err != nil {
			return err
		}

		// Reuse the original id when free.
		var existing model.Node
		err := tx.Select("id").Where("id = ?", snap.Node.ID).First(&existing).Error
		remap := errors.Is(err, gorm.ErrRecordNotFound)
		if err != nil && !remap {
			return err
		}

		newID := snap.Node.ID
		if remap {
			if err := tx.Model(&model.Node{}).Select("COALESCE(MAX(id),0)+1").Scan(&newID).Error; err != nil {
				return err
			}
		}
		restoredID = newID

		node := snap.Node
		node.ID = newID
		node.Status = 0
		if err := tx.Create(&node).Error; err != nil {
			return err
		}
		for _, ct := range snap.ChainTunnels {
			ct.ID = 0
			ct.NodeID = newID
			if err := tx.Create(&ct).Error; err != nil {
				return err
			}
		}
		for _, fp := range snap.ForwardPorts {
			fp.ID = 0
			fp.NodeID = newID
			if err := tx.Create(&fp).Error; err != nil {
				return err
			}
		}
		for _, fb := range snap.FederationBindings {
			fb.ID = 0
			fb.NodeID = newID
			if err := tx.Create(&fb).Error; err != nil {
				return err
			}
		}
		for _, k := range snap.Kernels {
			k.ID = 0
			k.NodeID = newID
			k.Status = "pending"
			if err := tx.Create(&k).Error; err != nil {
				return err
			}
		}
		if remap {
			// Point the surviving traffic history at the restored node.
			if err := tx.Model(&model.NodeTraffic{}).Where("node_id = ?", snap.Node.ID).Update("node_id", newID).Error; err != nil {
				return err
			}
		}
		return tx.Where("id = ?", id).Delete(&model.NodeArchive{}).Error
	})
	return restoredID, err
}

// PurgeNodeArchive removes the archive row and the surviving traffic history
// of its node.
func (r *Repository) PurgeNodeArchive(id int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var a model.NodeArchive
		if err := tx.Where("id = ?", id).First(&a).Error; err != nil {
			return normalizeNotFoundErr(err)
		}
		if a.Kind == "" || a.Kind == "node" {
			if err := tx.Where("node_id = ?", a.NodeID).Delete(&model.NodeTraffic{}).Error; err != nil {
				return err
			}
		}
		return tx.Where("id = ?", id).Delete(&model.NodeArchive{}).Error
	})
}
