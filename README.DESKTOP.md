cd /Users/r/Documents/workspace/NovelDock/desktop/frontend
pnpm install
pnpm dev


# 若还没装 Wails
go install github.com/wailsapp/wails/v2/cmd/wails@latest

cd /Users/r/Documents/workspace/NovelDock/desktop
wails doctor    # 可选，检查环境
wails dev       # 热重载：Go + 前端