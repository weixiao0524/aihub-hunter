# AIHub Hunter · GPT-6.3-Astra 宝藏猎手

基于 **[egoist/mygo](https://github.com/egoist/mygo)**（纯 Go、无 CGO、原生 WKWebView）构建的轻量级 macOS 桌面应用（成品约 11 MB / DMG 3.6 MB），无需浏览器 MCP 即可自动筛选 AIHub 上的 `gpt-6.3-astra` 渠道、并发执行双探针真伪与反降智检测、为每个渠道打上**推荐定位**，并支持确认后将主 API Key 切换至推荐分组。

## 核心能力

- **零浏览器直连**：通过 `~/.config/aihub/auth.json`（`chmod 600`）保存 `refresh_token`，带 `flock` 文件锁自动续签 JWT，支持 `aihub.top` / `aihub.dog` 容灾切换。
- **并发双探针（内嵌音频素材）**：仅使用独立测试 Key 轮切探测（不触碰主 Key），并发验证：
  - 原生 `input_audio` 盲听（精准识别 6.2 冒充 6.3、屏蔽音频代理）
  - `reasoning.effort = "disabled"` 反风控降智检测
  - `bogus_effort_test` 对照检测（抓包偷改思考强度）
  - `usage.input_tokens` 注入识别（区分零注入 `in=21/94` 与 OAuth 默认提示词池 `in≈3500`）
- **智能推荐定位与自动切换**：支持 `成本优先` / `稳定优先` / `零注入优先` 三种模式，自动打分并给出中文定位标签与适用场景，默认仅扫描，选择「扫描并自动切换」并确认后才会自动切换主 Key。
- **实时用量与缓存监控**：顶部实时展示主 Key 当前绑定分组、账户余额、近 30 次请求加权缓存率及首字 P50 延迟。

## 日常操作

- 三种推荐模式分别在本机记住最高倍率、扫描数量和是否包含历史异常渠道。点击「重置」仅恢复当前模式的默认值。自动切换需要每次单独确认。
- 点击「检测当前」可用测试 Key 检测主 Key 所在的分组；任意渠道也可点该行的「检测」，都无需手填 GID。检测可能产生用量。
- 在「扫描结果」点击「渠道对比」可并排查看两个分组。默认优先显示当前分组与本轮推荐。右侧的倍率差以左侧为基准，实际费用还取决于请求量和缓存。打开对比不发起检测。
- 按 ⌘↵ 开始扫描，按 ⌘F 搜索当前列表，按 Esc 清除搜索。扫描结果与候选渠道分别保留搜索词、排序和展开行，关闭窗口后清除。
- 扫描期间结果按检测完成的顺序逐条出现，未完成的渠道以占位行显示；左下角的「开始扫描」会变为「停止扫描」，结束后按综合分排序并给出推荐。
- 点击任意一行（或行首的箭头）展开详情：音频 / disabled 通过数、输入 tokens、缓存、成功率以及每次探针调用的明细。"当前"表示主 Key 所在分组，"推荐"表示本轮推荐渠道。

## 首次使用（无需抓包、无需填写任何 ID）

1. **登录**：首次打开点「登录 AIHub」，应用会弹出 AIHub 官网自己的登录页，用你平时的方式（账号密码、Linux.do 等）登录即可。应用不会看到你的密码，只在登录完成后读取登录凭证并保存到本机。
2. **选择 Key**：应用会列出你账号里的 API Key（按名称与用量显示，不显示 ID），并给出建议：
   - **日常使用的 Key**：你平时真正在用的那个，会被切换到推荐渠道。
   - **专用检测 Key**：仅用于检测，扫描时会反复切换它的分组，**不要选日常使用的 Key**。建议在官网单独新建一个，名称带「检测」或「test」，应用会优先识别。
   - 只有一个 Key 时，应用会引导你先到官网再建一个，不会替你猜。
3. **开始扫描**：之后与以往相同。以后可在左下角 **连接设置** 里重新登录或更换 Key。

登录凭证保存在 `~/.config/aihub/auth.json`（权限 `600`）。

### 高级：手动配置（可选）

已有 `refresh_token` 的用户仍可在 **连接设置 → 高级** 里粘贴；粘贴的凭证会先向服务器验证，通过后才会保存，无效凭证不会覆盖当前可用的登录。也可直接编辑 `auth.json`，`main_key_id` / `test_key_id` 均为可选（缺省时由应用引导选择）：

```json
{
  "base_url": "https://aihub.top",
  "relay_url": "https://aihub.dog",
  "refresh_token": "<YOUR_REFRESH_TOKEN>",
  "main_key_id": 0,
  "test_key_id": 0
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
