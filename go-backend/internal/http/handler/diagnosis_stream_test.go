package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestDiagnosisStreamEventEncoding guards ELYRA-051 (diagnosis_stream.go
// 无同名测试):NDJSON 事件编码必须可被逐行 JSON 解析,进度汇总在部分
// 失败时如实反映 failed 计数。
func TestDiagnosisStreamEventEncoding(t *testing.T) {
	rec := httptest.NewRecorder()
	flusher := &nopFlusher{rec}
	enc := json.NewEncoder(rec)
	if err := writeDiagnosisStreamEvent(enc, flusher, "progress", map[string]interface{}{"done": 1}); err != nil {
		t.Fatal(err)
	}
	var evt struct {
		Type string `json:"type"`
		Data struct {
			Done int `json:"done"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &evt); err != nil {
		t.Fatalf("NDJSON line not parseable: %v (%s)", err, rec.Body.String())
	}
	if evt.Type != "progress" || evt.Data.Done != 1 {
		t.Fatalf("event = %+v", evt)
	}
}

func TestSummarizeDiagnosisProgress(t *testing.T) {
	got := summarizeDiagnosisProgress([]map[string]interface{}{
		{"success": true}, {"success": true}, {"success": false},
	})
	if got.Total != 3 || got.Completed != 3 || got.Success != 2 || got.Failed != 1 {
		t.Fatalf("progress = %+v", got)
	}
}

type nopFlusher struct{ http.ResponseWriter }

func (nopFlusher) Flush() {}
