package main

import (
	"testing"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
)

func TestMatchedBlockRuleAndHotkeyFiltering(t *testing.T) {
	a := &App{}
	cfg := store.DefaultConfig()
	cfg.BlockRules = []store.AppBlockRule{
		{App: "allgame.exe", Mode: "all"},
		{App: "onlygame.exe", Mode: "only", Hotkeys: []string{"features:translate"}},
		{App: "exceptgame.exe", Mode: "except", Hotkeys: []string{"auto:clicker", "macro:test"}},
	}

	// 未命中规则
	if r := a.matchedBlockRule(cfg, platform.App{Name: "notepad.exe"}); r != nil {
		t.Fatalf("expected nil rule, got %+v", r)
	}
	if ruleBlocksHotkey(nil, "features:translate") {
		t.Error("nil rule should not block any hotkey")
	}

	// all 模式
	allRule := a.matchedBlockRule(cfg, platform.App{Name: "AllGame.exe"})
	if allRule == nil || !ruleBlocksHotkey(allRule, "main") || !ruleBlocksHotkey(allRule, "auto:clicker") {
		t.Fatalf("all rule should block all hotkeys, got %+v", allRule)
	}

	// only 模式：仅屏蔽选中项，保留鼠标宏与唤出
	onlyRule := a.matchedBlockRule(cfg, platform.App{Name: "onlygame.exe"})
	if onlyRule == nil {
		t.Fatal("expected onlyRule")
	}
	if !ruleBlocksHotkey(onlyRule, "features:translate") {
		t.Error("only rule should block features:translate")
	}
	if ruleBlocksHotkey(onlyRule, "auto:clicker") || ruleBlocksHotkey(onlyRule, "main") {
		t.Error("only rule should keep other hotkeys")
	}

	// except 模式：仅保留选中项，屏蔽其他所有
	exceptRule := a.matchedBlockRule(cfg, platform.App{Name: "exceptgame.exe"})
	if exceptRule == nil {
		t.Fatal("expected exceptRule")
	}
	if ruleBlocksHotkey(exceptRule, "auto:clicker") || ruleBlocksHotkey(exceptRule, "macro:test") {
		t.Error("except rule should keep selected hotkeys")
	}
	if !ruleBlocksHotkey(exceptRule, "features:translate") || !ruleBlocksHotkey(exceptRule, "main") {
		t.Error("except rule should block non-selected hotkeys")
	}
}
