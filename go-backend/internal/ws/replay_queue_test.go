package ws

import (
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/repo"
)

// TestReplayQueueBasics guards ELYRA-018:断链丢失的幂等变异命令进入
// 有界去重队列;非幂等命令不重放。
func TestReplayQueueBasics(t *testing.T) {
	if !isReplayableMutation("UpdateService") || !isReplayableMutation("SetProtocol") || !isReplayableMutation("TuneCancel") {
		t.Fatal("idempotent mutations must be replayable")
	}
	for _, cmd := range []string{"RotateSecret", "UpgradeAgent", "RollbackAgent", "TuneStart", "TcpPing"} {
		if isReplayableMutation(cmd) {
			t.Fatalf("%s must NOT be replayed", cmd)
		}
	}

	r, err := repo.Open(filepath.Join(t.TempDir(), "replay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	s := NewServer(r, "test-jwt-secret")

	// 断链失败路径:离线节点的 pending 不存在,直接验证队列语义。
	s.mu.Lock()
	for i := 0; i < maxReplayPerNode+10; i++ {
		s.enqueueReplayLocked(7, replayCommand{Type: "UpdateService", Data: map[string]interface{}{"n": i}})
	}
	s.mu.Unlock()
	s.mu.RLock()
	n := len(s.replayQueues[7])
	s.mu.RUnlock()
	if n != maxReplayPerNode {
		t.Fatalf("queue must be bounded at %d, got %d", maxReplayPerNode, n)
	}

	// 去重:同类型同数据只入队一次。
	s.mu.Lock()
	s.replayQueues = make(map[int64][]replayCommand)
	s.enqueueReplayLocked(7, replayCommand{Type: "UpdateService", Data: map[string]interface{}{"n": 1}})
	s.enqueueReplayLocked(7, replayCommand{Type: "UpdateService", Data: map[string]interface{}{"n": 1}})
	s.enqueueReplayLocked(7, replayCommand{Type: "UpdateService", Data: map[string]interface{}{"n": 2}})
	s.mu.Unlock()
	s.mu.RLock()
	n = len(s.replayQueues[7])
	s.mu.RUnlock()
	if n != 2 {
		t.Fatalf("dedupe failed: %d", n)
	}
	_ = time.Now()
}
