package handler

import (
	"fmt"
	"strings"
)

// CROSS-007 版本线门禁:VERSIONING.md 矩阵的代码强制面。
// 每个 Agent 版本行要求面板不低于对应版本;下发升级/安装命令前,
// 目标 Agent 版本高于当前面板的兼容线时直接拒绝,而非等 Agent 报
// "未知命令"或装出面板无法管理的版本。

// agentMinPanelVersion 是 VERSIONING.md 矩阵(agent 版本 → 最低面板版本)。
// 查询语义:取 ≤ 目标版本的最近一行作为兼容线(要求单调,新行覆盖旧行)。
var agentMinPanelVersion = []struct {
	Agent string
	Panel string
}{
	{"5.17.0", "5.12.25"},
	{"5.16.0", "5.12.25"},
	{"5.15.0", "5.12.25"},
	{"5.14.2", "5.12.22"},
	{"5.14.1", "5.12.22"},
	{"5.14.0", "5.12.22"},
	{"5.13.11", "5.12.21"},
	{"5.13.10", "5.12.21"},
	{"5.13.9", "5.12.21"},
	{"5.13.8", "5.12.21"},
	{"5.13.7", "5.12.21"},
	{"5.13.6", "5.12.21"},
	{"5.13.5", "5.12.19"},
	{"5.13.4", "5.12.19"},
	{"5.13.3", "5.12.19"},
	{"5.13.2", "5.12.19"},
	{"5.13.1", "5.12.19"},
	{"5.13.0", "5.12.19"},
	{"5.12.2", "5.7.0"},
	{"5.12.1", "5.7.0"},
	{"5.12.0", "5.12.15"},
	{"5.11.0", "5.7.0"},
	{"5.10.0", "5.7.0"},
	{"5.8.0", "5.7.0"},
	{"5.7.0", "5.7.0"},
	{"5.5.0", "5.5.0"},
	{"5.0.0", "5.0.0"},
}

// ensureAgentVersionSupportedByPanel 在升级/安装前校验目标 Agent 版本
// 与当前面板版本的兼容线(dev 面板放行,便于开发环境)。
func ensureAgentVersionSupportedByPanel(targetVersion string) error {
	target := strings.TrimSpace(targetVersion)
	if target == "" {
		return nil
	}
	panel := currentPanelVersion()
	if panel == "dev" || panel == "" {
		return nil
	}
	for _, row := range agentMinPanelVersion {
		if compareReleaseVersions(row.Agent, target) <= 0 {
			if compareReleaseVersions(panel, row.Panel) < 0 {
				return fmt.Errorf("Agent %s 需要面板 ≥ %s(当前 %s),请先升级面板", target, row.Panel, panel)
			}
			return nil
		}
	}
	return nil
}
