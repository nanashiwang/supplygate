package antigravity

import (
	_ "embed"
	"encoding/json"
	"runtime"
	"strings"
)

// officialToolsTemplate 是官方 Antigravity 客户端 2.39.0 请求中 tools 字段的原文，
// 其中 run_command 描述里的运行环境以 {{OS}}、{{SHELL}} 占位符保留。
//
//go:embed official_tools.txt
var officialToolsTemplate string

type officialToolDecl struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// OfficialToolsJSON 返回渲染后的官方内置 tools 字段原始 JSON。
func OfficialToolsJSON() json.RawMessage {
	return json.RawMessage(strings.NewReplacer(
		"{{OS}}", officialOSName(),
		"{{SHELL}}", officialShellName(),
	).Replace(officialToolsTemplate))
}

// OfficialBuiltinTools 返回官方客户端内置的 functionDeclarations 工具声明（按官方顺序）。
func OfficialBuiltinTools() []GeminiFunctionDecl {
	rendered := string(OfficialToolsJSON())

	var wrapper []struct {
		FunctionDeclarations []officialToolDecl `json:"functionDeclarations"`
	}
	if err := json.Unmarshal([]byte(rendered), &wrapper); err != nil {
		return nil
	}
	decls := make([]GeminiFunctionDecl, 0, len(wrapper))
	for _, w := range wrapper {
		for _, d := range w.FunctionDeclarations {
			decls = append(decls, GeminiFunctionDecl{
				Name:          d.Name,
				Description:   d.Description,
				rawParameters: d.Parameters,
			})
		}
	}
	return decls
}

// officialOSName 返回与官方客户端 run_command 描述一致的 OS 名称。
func officialOSName() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "windows":
		return "windows"
	default:
		return runtime.GOOS
	}
}

// officialShellName 返回对应 OS 的默认 shell 名称。
func officialShellName() string {
	switch runtime.GOOS {
	case "darwin":
		return "zsh"
	case "windows":
		return "powershell"
	default:
		return "bash"
	}
}
