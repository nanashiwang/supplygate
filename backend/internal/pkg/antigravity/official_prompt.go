package antigravity

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// officialSystemInstructionTemplate 是官方 Antigravity 客户端 2.39.0 请求中的 systemInstruction 原文，
// 其中随客户端环境变化的部分以占位符保留：{{OS}}、{{APP_DATA_DIR}}、{{CONVERSATION_ID}}、{{ARTIFACT_DIR}}。
//
//go:embed official_system_instruction.txt
var officialSystemInstructionTemplate string

// renderOfficialSystemInstruction 渲染官方 systemInstruction 提示词，
// 用当前运行环境与会话 ID 填充占位符，使请求特征与官方客户端一致。
func renderOfficialSystemInstruction(conversationID string) string {
	osVersion := runtime.GOOS
	switch runtime.GOOS {
	case "darwin":
		osVersion = "mac"
	case "windows":
		osVersion = "windows"
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "/"
	}
	appDataDir := filepath.Join(home, ".gemini", "antigravity-cli")
	artifactDir := filepath.Join(appDataDir, "brain", conversationID)
	r := strings.NewReplacer(
		"{{OS}}", osVersion,
		"{{APP_DATA_DIR}}", appDataDir,
		"{{CONVERSATION_ID}}", conversationID,
		"{{ARTIFACT_DIR}}", artifactDir,
	)
	return r.Replace(officialSystemInstructionTemplate)
}
