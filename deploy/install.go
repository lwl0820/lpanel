package deploy

import _ "embed"

// 主面板提供随当前版本发布的安装脚本。
//
//go:embed install.sh
var InstallScript []byte
