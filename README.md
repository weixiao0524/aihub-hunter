# AIHub Hunter · GPT-6.3-Astra 宝藏猎手

基于 **[egoist/mygo](https://github.com/egoist/mygo)**（纯 Go、无 CGO、原生 WKWebView）构建的轻量级 macOS 桌面应用（成品约 11 MB / DMG 3.6 MB），无需浏览器 MCP 即可自动筛选 AIHub 上的 `gpt-6.3-astra` 渠道、并发执行双探针真伪与反降智检测、为每个渠道打上**推荐定位**，并支持一键将主 API Key 切换至最优分组。

## 核心能力

- **零浏览器直连**：通过 `~/.config/aihub/auth.json`（`chmod 600`）保存 `refresh_token`，带 `flock` 文件锁自动续签 JWT，支持 `aihub.top` / `aihub.dog` 容灾切换。
- **并发双探针（内嵌音频素材）**：仅使用独立测试 Key 轮切探测（不触碰主 Key），并发验证：
  - 原生 `input_audio` 盲听（精准识别 6.2 冒充 6.3、屏蔽音频代理）
  - `reasoning.effort = "disabled"` 反风控降智检测
  - `bogus_effort_test` 对照检测（抓包偷改思考强度）
  - `usage.input_tokens` 注入识别（区分零注入 `in=21/94` 与 OAuth 默认提示词池 `in≈3500`）
- **智能推荐定位与自动切换**：支持 `宝藏捡漏` / `客户稳健` / `零注入优先` 三种模式，自动打分并给出中文定位标签与适用场景，可一键自动切换主 Key。
- **实时用量与缓存监控**：顶部实时展示主 Key 当前绑定分组、账户余额、近 30 次请求加权缓存率及首字 P50 延迟。

## 凭证配置

在 `~/.config/aihub/auth.json`（权限 `600`）配置，或在应用右上角 **⚙ 设置** 中直接填写：

```json
{
  "base_url": "https://aihub.top",
  "relay_url": "https://aihub.dog",
  "refresh_token": "<YOUR_REFRESH_TOKEN>",
  "main_key_id": 97787,
  "test_key_id": 261522
}
```

## 开发与打包

需要 Go `1.27.3+`（或 `GOTOOLCHAIN=auto` 自动切换）与 `bun`：

```bash
bun install

# 生成 Go -> TypeScript 绑定
GOTOOLCHAIN=auto go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13 generate

# 运行测试
GOTOOLCHAIN=auto go test ./internal/aihub -v

# 编译打包 macOS .app 与 .dmg（输出在 build/darwin-arm64/）
GOTOOLCHAIN=auto go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13 build
```
