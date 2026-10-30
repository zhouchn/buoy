# M0 地基验证报告 —— MyGo 是否可用

日期:2026-10-29 · 结论:**通过,采用 MyGo,不切 Wails v3**

验证产物在 `spike-m0/shell-test`(一次性 spike,可随时删除)。

---

## 环境

| 项 | 版本 | 要求 | 结果 |
|---|---|---|---|
| Go | 1.27.3 darwin/arm64 | ≥ 1.27.3 | ✅ 刚好满足 |
| Bun | 1.4.2 | 需要 | ✅ |
| MyGo | 0.7.3 | — | ✅ 脚手架一次成功 |

## 四项验证

### 1. 能跑起窗口 ✅

`bunx mygo-cli init` 一次成功,生成的模板已包含 Go↔TS 双向绑定示例(`mygo.Bind` + 自动生成 `src/mygo.ts`)、事件推送(`mygo.NewEvent`)、窗口状态记忆(`StateKey`)。

打包后的 `.app` 启动正常,进程存活并注册为前台应用。

### 2. 能 codesign ⚠️ 有条件通过

```
Format=app bundle with Mach-O thin (arm64)
Signature=adhoc
```

签名流程本身打通了(构建日志里 `✓ Signed shell-test.app`),但默认是 **adhoc 签名**,`spctl -a` 判定 `rejected`。

**要对外分发,必须配 Developer ID 证书**(`macos.signingIdentity`)**并开启公证**(`macos.notarize`),这需要一个**付费 Apple Developer 账号**。

这不是 MyGo 的限制,换 Wails 同样如此——是 macOS 分发的硬门槛。**但它是个前置条件,发给同事之前必须先解决**,否则对方双击会被 Gatekeeper 拦下。

### 3. 能打 dmg ✅

```
build/darwin-arm64/
  shell-test.app              9.4 MB
  shell-test-0.1.0-arm64.dmg  2.9 MB
```

全流程(生成 TS 客户端 → 构建前端 → 编译 → 签名 → 打 dmg)**14.8 秒**。dmg 窗口自带「拖进 Applications」的布局。

### 4. 能交叉编译 ✅ 超出预期

在 macOS 上一条命令直接产出 Linux 和 Windows 的完整分发物,**无 cgo、无需目标平台工具链**,耗时 14.3 秒:

```
build/linux-amd64/
  shell-test                           9.2 MB
  shell-test_0.1.0_amd64.deb           3.9 MB
  shell-test-0.1.0-linux-amd64.tar.gz  3.9 MB
  install.sh                           7 KB   ← 装到 ~/.local,支持自更新
  shell-test.desktop / .png
build/windows-amd64/
  shell-test.exe                       9.6 MB
```

Windows 的 NSIS 安装包因本机没装 `makensis` 被跳过,属预期内。

## 顺带发现

- **`-platform` 的语法是 `GOOS/GOARCH`**(`linux/amd64`),不是文档里写的 `linux-amd64`,后者直接报 `invalid platform`。小坑,记一笔
- **内置签名自动更新**需要 `mygo keygen` 生成密钥并通过 `MYGO_UPDATER_PRIVATE_KEY` 注入,还支持增量更新。本次未验证,留到 M5
- MyGo 还能把**原生 UI 编译成 wasm 跑在浏览器里**。对本项目没用,但说明这个框架的野心不小

## 结论与影响

**M0 通过。采用 MyGo,立项文档里的 R3(地基风险)可以降级。**

体积和速度都远好于预期:9.4 MB 的 app、15 秒的全量构建、一台 Mac 出三平台分发物。`core / cli / desktop` 的三层切分仍然保留——不是因为还担心 MyGo,而是因为它本来就让 `core` 可测、让 CLI 能进 CI。

**新增一条待办**:确认是否有可用的 Apple Developer 账号(Developer ID 证书 + 公证)。没有的话,v1 只能在自己机器上跑,发不出去——这会直接卡住「找 QA 同事试用」这个关键验证动作。
