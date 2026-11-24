.PHONY: build build-web linux release desktop clean vet

# 构建前端（产物输出到 web/dist，随后被 go:embed 嵌入）
build-web:
	cd web && npm install --no-audit --no-fund && npm run build

# 本机构建（嵌入当前 web/dist）
build:
	CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/hanyuxin$(shell go env GOEXE) ./cmd/server

# 面板目标平台：Linux（amd64），单二进制
linux: build-web
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/hanyuxin ./cmd/server

linux-arm64: build-web
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/hanyuxin-arm64 ./cmd/server

# Windows 桌面客户端（内嵌 WebView2 浏览器，单 exe；-H windowsgui 隐藏控制台）
desktop:
	go build -trimpath -ldflags "-H windowsgui -s -w" -o bin/hanyuxin-desktop.exe ./cmd/desktop

release: linux linux-arm64 agent agent-arm64
	cd bin && tar -czf hanyuxin-linux-amd64.tar.gz hanyuxin hanyuxin-agent && tar -czf hanyuxin-linux-arm64.tar.gz hanyuxin-arm64 hanyuxin-agent-arm64

agent: build-web
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/hanyuxin-agent ./cmd/agent

agent-arm64: build-web
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/hanyuxin-agent-arm64 ./cmd/agent

vet:
	go vet ./...

clean:
	rm -rf bin
